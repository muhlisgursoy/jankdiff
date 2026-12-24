package capture

import (
	"github.com/muhlisgursoy/jankdiff/internal/model"
	"testing"
)

func TestTriggerOffsetAndDuplicatePaints(t *testing.T) {
	for _, delay := range []int{0, 400} {
		trigger := 10000 + delay
		r := recording{frames: []model.Frame{{T: trigger - 180}, {T: trigger - 12, Data: []byte{5}}, {T: trigger + 37}, {T: trigger + 37, Data: []byte{8}}, {T: trigger + 300}}}
		frames, err := r.finish(float64(trigger), 250)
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
