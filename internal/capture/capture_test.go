package capture

import (
	"errors"
	"net/url"
	"testing"
	"time"

	"github.com/chromedp/cdproto/page"
	"github.com/muhlisgursoy/jankdiff/internal/model"
)

func TestTriggerOffsetAndDuplicatePaints(t *testing.T) {
	for _, delay := range []int{0, 400} {
		trigger := 10000 + delay
		r := recording{frames: []model.Frame{{T: trigger - 180}, {T: trigger - 12, Data: []byte{5}}, {T: trigger + 37}, {T: trigger + 37, Data: []byte{8}}, {T: trigger + 300}}}
		frames, err := r.finish(float64(trigger), 250, -1)
		if err != nil || len(frames) != 2 || frames[0].T != 0 || frames[0].Data[0] != 5 || frames[1].T != 37 || frames[1].Data[0] != 8 {
			t.Fatalf("delay %d, frames=%v err=%v", delay, frames, err)
		}
	}
}

func TestBadInput(t *testing.T) {
	for _, url := range []string{"", "file:///etc/hosts", "about:blank", "http://a:b@localhost"} {
		if _, err := Run(t.Context(), url, Options{CPU: 1}); err == nil {
			t.Fatalf("accepted %q", url)
		}
	}
	for _, step := range []Step{{Action: "click"}, {Action: "eval"}, {Action: "wait", MS: -4}, {Action: "scroll"}} {
		if err := step.validate(); err == nil {
			t.Fatalf("accepted %+v", step)
		}
	}
}

func TestDrainWaitsAndClosesAdmission(t *testing.T) {
	r := &recording{awaitingDocument: true}
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	sentinel := errors.New("ack failed")
	r.accept(&page.EventScreencastFrame{}, func(int64) error { close(entered); <-release; return sentinel })
	<-entered
	go func() { r.drain(); close(done) }()
	select {
	case <-done:
		t.Fatal("drained with pending ack")
	case <-time.After(10 * time.Millisecond):
	}
	close(release)
	<-done
	r.accept(&page.EventScreencastFrame{}, func(int64) error { t.Error("ack admitted after drain"); return nil })
	r.drain()
	if !errors.Is(r.err, sentinel) || len(r.frames) != 0 {
		t.Fatalf("initial frames or ack error: %+v", r)
	}
}

func TestFirstPaintAfterTrigger(t *testing.T) {
	r := recording{frames: []model.Frame{{T: 1021}, {T: 1041}}}
	f, err := r.finish(1000, 100, -1)
	if err != nil || len(f) != 2 || f[0].T != 0 || f[1].T != 41 {
		t.Fatalf("incorrect frame origin: %+v %v", f, err)
	}
}

func TestDiscardQueuedBlankPaint(t *testing.T) {
	r := recording{frames: []model.Frame{{T: 997, Data: []byte{1}}, {T: 1007, Data: []byte{2}}, {T: 1057, Data: []byte{3}}, {T: 1081, Data: []byte{4}}}}
	f, err := r.finish(1000, 100, 27)
	if err != nil || len(f) != 2 || f[0].Data[0] != 3 || f[0].T != 0 || f[1].T != 81 {
		t.Fatalf("initial blank or changed timing: %v %v", f, err)
	}
}

func TestDocumentPolicy(t *testing.T) {
	for raw, want := range map[string]bool{
		"http://localhost:3000/": true, "http://127.0.0.1": true, "https://[::1]:3000/": true,
		"http://example.org": false, "https://localhost.example.org": false, "file:///tmp/a": false,
		"http://user@localhost": false,
	} {
		u, err := url.Parse(raw)
		if err != nil || localDocument(u) != want {
			t.Errorf("wrong decision for %s", raw)
		}
	}
}
