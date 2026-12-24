package diff

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"

	"github.com/muhlisgursoy/jankdiff/internal/model"
)

func recording(t *testing.T, pairs ...int) model.Capture {
	t.Helper()
	c := model.Capture{Version: model.Version, Trace: model.Trace{Width: 32, Height: 20, Duration: 1000}}
	for i := 0; i < len(pairs); i += 2 {
		im := image.NewGray(image.Rect(0, 0, 32, 20))
		for y := 0; y < 20; y++ {
			for x := 0; x < 32; x++ {
				im.SetGray(x, y, color.Gray{Y: uint8(pairs[i+1])})
			}
		}
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, im, nil); err != nil {
			t.Fatal(err)
		}
		c.Frames = append(c.Frames, model.Frame{T: pairs[i], Data: buf.Bytes()})
	}
	return c
}

func TestTemporalCases(t *testing.T) {
	for _, test := range []struct {
		name        string
		paints      []int
		kind        string
		peak, final float64
	}{
		{"small color drift", []int{0, 20}, "", 0, 0},
		{"flicker", []int{0, 0, 400, 255, 465, 0}, "flicker", 100, 0},
		{"single 110ms flash", []int{0, 0, 400, 255, 510, 0}, "flicker", 100, 0},
		{"brief non-return", []int{0, 0, 400, 255, 445, 60, 475, 0}, "", 100, 0},
		{"sustained", []int{0, 0, 200, 90, 800, 0}, "visual", 100, 0},
		{"late mismatch", []int{0, 0, 999, 255}, "visual", 100, 100},
		{"last paint", []int{0, 0, 1000, 255}, "visual", 100, 100},
	} {
		t.Run(test.name, func(t *testing.T) {
			r, err := Compare(recording(t, 0, 0), recording(t, test.paints...), model.DefaultBudget(), "test")
			if err != nil {
				t.Fatal(err)
			}
			s := r.Summary
			if s.Peak != test.peak || s.Final != test.final {
				t.Fatalf("pixels %+v", s)
			}
			if test.kind == "" {
				if len(s.Findings) != 0 || s.Verdict != "pass" {
					t.Fatalf("false positive %+v", s)
				}
			} else if len(s.Findings) != 1 || s.Findings[0].Type != test.kind || s.Verdict != "fail" {
				t.Fatalf("wrong finding %+v", s)
			}
		})
	}
}

func TestMatchedMotion(t *testing.T) {
	a := recording(t, 0, 0, 100, 180, 140, 0)
	b := recording(t, 0, 0, 105, 180, 145, 0)
	r, err := Compare(a, b, model.DefaultBudget(), "test")
	if err != nil {
		t.Fatal(err)
	}
	if r.Summary.Peak != 0 || r.Summary.Verdict != "pass" || r.Summary.Candidate.Flickers != 1 || len(r.Images) != 2 {
		t.Fatalf("matched: %+v", r.Summary)
	}
}

func TestTelemetryAndBudgets(t *testing.T) {
	a, b := recording(t, 0, 0), recording(t, 0, 0, 100, 255, 410, 0)
	b.Trace.Shifts = []model.Shift{{T: 85, Value: .09, Sources: []model.Source{{Selector: "#bag"}}}, {T: 410, Value: .06}}
	b.Trace.LongFrames = []model.LongFrame{{T: 200, Duration: 92, Scripts: []model.Script{{Function: "recalc", URL: "http://localhost/sticky.js"}}}}
	r, err := Compare(a, b, model.DefaultBudget(), "test")
	if err != nil {
		t.Fatal(err)
	}
	fs := r.Summary.Findings
	if len(fs) != 2 || fs[0].Detail != "#bag" || fs[0].Visual == nil || fs[0].Visual.Peak != 100 || fs[1].Detail != "recalc · sticky.js" {
		t.Fatalf("unattributed %+v", fs)
	}
	relaxed := model.Budget{CLS: .2, LoAF: 92, Pixels: 100}
	r, err = Compare(a, b, relaxed, "test")
	if err != nil || r.Summary.Verdict != "pass" {
		t.Fatal(err, r)
	}
}

func TestSessionWindow(t *testing.T) {
	tr := model.Trace{}
	for i := 0; i <= 7; i++ {
		tr.Shifts = append(tr.Shifts, model.Shift{T: 900 * i, Value: .01})
	}
	tr.Shifts = append(tr.Shifts, model.Shift{T: 7300, Value: .025})
	m, _, _ := metrics(tr, 0)
	if m.CLS < .0599 || m.CLS > .0601 {
		t.Fatalf("wrong window: %.4f", m.CLS)
	}
}

func TestInvalidCaptures(t *testing.T) {
	a := recording(t, 0, 0)
	for _, edit := range []func(*model.Capture){
		func(b *model.Capture) { b.Trace.Width++ },
		func(b *model.Capture) { b.Frames[0].Data = nil },
		func(b *model.Capture) { b.Frames[1].T = 0 },
		func(b *model.Capture) { b.Version = "0" },
		func(b *model.Capture) { b.Trace.Trigger = "hover #main" },
	} {
		b := recording(t, 0, 0, 20, 1)
		edit(&b)
		if _, err := Compare(a, b, model.DefaultBudget(), ""); err == nil {
			t.Fatal("invalid capture accepted")
		}
	}
}
