package diff

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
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
	m, _ := metrics(tr, 0)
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

func TestMultipleBreachesAndBaseline(t *testing.T) {
	a, b := recording(t, 0, 12), recording(t, 0, 12)
	a.Trace.Duration = 3000
	b.Trace.Duration = 3000
	b.Frames[0].T = 8
	a.Trace.LongFrames = []model.LongFrame{{T: 100, Duration: 112}}
	b.Trace.LongFrames = []model.LongFrame{{T: 100, Duration: 112}, {T: 900, Duration: 140}, {T: 2200, Duration: 129}}
	b.Trace.Shifts = []model.Shift{{T: 300, Value: .08}, {T: 1800, Value: .12}}
	budget := model.DefaultBudget()
	headroom := 10.0
	budget.LoAFDelta = &headroom
	r, err := Compare(a, b, budget, "test")
	if err != nil {
		t.Fatal(err)
	}
	fs := r.Summary.Findings
	if len(fs) != 4 || fs[0].T != 300 || fs[1].T != 900 || fs[2].T != 1800 || fs[3].T != 2200 || r.Summary.Candidate.CLS != .12 || r.Timeline[0].Pixels != 0 {
		t.Fatalf("wrong events: %+v", r.Summary)
	}
	r, err = Compare(a, a, budget, "test")
	if err != nil || r.Summary.Verdict != "pass" {
		t.Fatal(err, r.Summary)
	}
}

func TestBadgeCrossingTile(t *testing.T) {
	capture := func(dwell int, step image.Point, blink bool) model.Capture {
		c := model.Capture{Version: model.Version, Trace: model.Trace{Width: 320, Height: 192, Duration: 500}}
		center := image.Rect(120, 72, 160, 96)
		for i, stamp := range []int{0, 100, 100 + dwell} {
			im := image.NewGray(image.Rect(0, 0, 320, 192))
			if blink {
				// A real blink between stationary lookalikes must still count.
				for _, offset := range []int{-1, 0, 1} {
					if offset != 0 || i == 1 {
						draw.Draw(im, center.Add(step.Mul(offset)), image.White, image.Point{}, draw.Src)
					}
				}
			} else {
				draw.Draw(im, center.Add(step.Mul(i-1)), image.White, image.Point{}, draw.Src)
			}
			var buf bytes.Buffer
			if err := jpeg.Encode(&buf, im, nil); err != nil {
				t.Fatal(err)
			}
			c.Frames = append(c.Frames, model.Frame{T: stamp, Data: buf.Bytes()})
		}
		return c
	}
	for _, step := range []image.Point{{X: 40}, {Y: -24}, {X: -40, Y: 24}, {X: 80}, {X: 60, Y: -12}} {
		r, err := Compare(capture(127, step, false), capture(124, step, false), model.DefaultBudget(), "badge")
		if err != nil {
			t.Fatal(err)
		}
		if r.Summary.Verdict != "pass" || r.Summary.Candidate.Flickers != 0 {
			t.Errorf("step %v flagged motion: %+v", step, r.Summary)
		}
	}
	step := image.Pt(40, 0)
	r, err := Compare(capture(240, step, true), capture(80, step, true), model.DefaultBudget(), "blink")
	if err != nil {
		t.Fatal(err)
	}
	if r.Summary.Candidate.Flickers != 1 || r.Summary.Verdict != "fail" {
		t.Errorf("missed stationary flash: %+v", r.Summary)
	}
}

func TestLocalFlashDuringMotion(t *testing.T) {
	bounds := sampleGrid(390, 844)
	if bounds.Dx() != 148 || bounds.Dy() != 320 {
		t.Fatalf("wrong aspect: %v", bounds)
	}
	paint := func(bg byte, flash bool) *image.RGBA {
		im := image.NewRGBA(bounds)
		for y := 0; y < bounds.Dy(); y++ {
			for x := 0; x < bounds.Dx(); x++ {
				if x < 40 && y < 80 {
					if flash {
						im.SetRGBA(x, y, color.RGBA{255, 255, 255, 255})
					}
				} else {
					im.SetRGBA(x, y, color.RGBA{bg, bg, bg, 255})
				}
			}
		}
		return im
	}
	d := new(flashDetector)
	a, b, c, e := paint(0, false), paint(55, true), paint(104, true), paint(160, false)
	if _, ok := d.observe(a, b, 15); ok {
		t.Fatal("early flash")
	}
	if _, ok := d.observe(b, c, 54); ok {
		t.Fatal("motion alone flagged")
	}
	f, ok := d.observe(c, e, 90)
	if !ok || f.T != 15 || f.End != 90 {
		t.Fatalf("missed localized flash %+v", f)
	}
}
