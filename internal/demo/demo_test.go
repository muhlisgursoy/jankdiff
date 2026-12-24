//go:build e2e

package demo

import (
	"context"
	"testing"
	"time"

	"github.com/muhlisgursoy/jankdiff/internal/capture"
	"github.com/muhlisgursoy/jankdiff/internal/diff"
	"github.com/muhlisgursoy/jankdiff/internal/model"
	"github.com/muhlisgursoy/jankdiff/internal/report"
)

func TestLive(t *testing.T) {
	s := Start()
	defer s.Close()
	ctx, stop := context.WithTimeout(t.Context(), 60*time.Second)
	defer stop()
	take := func(path string) model.Capture {
		r, err := capture.Run(ctx, s.URL+path, capture.Options{CPU: 1, Duration: 1750 * time.Millisecond, Steps: Flow()})
		if err != nil {
			t.Fatal(err)
		}
		if len(r.Frames) < 4 {
			t.Fatalf("only %d paints", len(r.Frames))
		}
		t.Logf("%s %d paints, %d shifts, %d long frames", path, len(r.Frames), len(r.Trace.Shifts), len(r.Trace.LongFrames))
		return r
	}
	a, b := take("/base"), take("/candidate")
	compare := func(second model.Capture) *model.Report {
		r, err := diff.Compare(a, second, model.DefaultBudget(), "Live")
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("summary: %+v", r.Summary)
		return r
	}
	r := compare(b)
	if r.Summary.Verdict != "fail" || r.Summary.Candidate.CLS < .10 || r.Summary.Candidate.Flickers < 1 || r.Summary.Final != 0 {
		t.Fatal("expected flash, significant shift and identical final images")
	}
	layout, slow := false, false
	for _, s := range b.Trace.Shifts {
		for _, node := range s.Sources {
			if node.Selector == "#summary" {
				layout = true
			}
		}
	}
	for _, l := range b.Trace.LongFrames {
		for _, script := range l.Scripts {
			if script.Function == "recalcStickySummary" && script.Layout > 0 && l.Duration > 80 {
				slow = true
			}
		}
	}
	if !layout || !slow {
		t.Fatalf("missing Chrome attribution: %+v", b.Trace)
	}
	if err := report.Write(t.TempDir(), r); err != nil {
		t.Fatal(err)
	}
	if compare(take("/base")).Summary.Verdict != "pass" {
		t.Fatal("clean control failed")
	}
}
