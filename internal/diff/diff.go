// Package diff compares recorded frames in trigger-relative time.
package diff

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"math"
	"path"
	"slices"

	"github.com/muhlisgursoy/jankdiff/internal/model"
	"golang.org/x/image/draw"
)

const (
	minVisualMS    = 100
	maxFlashMS     = 125
	pixelTolerance = 28
)

func validate(c model.Capture) error {
	if c.Version != model.Version {
		return errors.New("unsupported capture version")
	}
	t := c.Trace
	if t.Width <= 0 || t.Height <= 0 || t.Width > 4096 || t.Height > 4096 || t.Duration <= 0 || t.Duration > 600000 {
		return errors.New("invalid viewport or duration")
	}
	if len(c.Frames) == 0 || len(c.Frames) > 480 {
		return errors.New("expected 1 to 480 frames")
	}
	last, size := -1, 0
	for _, f := range c.Frames {
		size += len(f.Data)
		if f.T <= last || f.T > t.Duration || size > 48<<20 {
			return errors.New("invalid capture size or timestamps")
		}
		last = f.T
	}
	return nil
}

// Compare holds the most recent painted frame across idle time. This preserves
// brief changes between arbitrary sampling grid points. Treat paints in the two
// streams up to 6 ms apart as simultaneous to absorb small scheduling variations.
func Compare(a, b model.Capture, budget model.Budget, title string) (*model.Report, error) {
	if err := budget.Validate(); err != nil {
		return nil, err
	}
	if err := validate(a); err != nil {
		return nil, fmt.Errorf("base: %w", err)
	}
	if err := validate(b); err != nil {
		return nil, fmt.Errorf("candidate: %w", err)
	}
	if a.Trace.Width != b.Trace.Width || a.Trace.Height != b.Trace.Height || a.Trace.Trigger != b.Trace.Trigger {
		return nil, errors.New("captures must have the same viewport and trigger")
	}
	r := &model.Report{Version: model.Version, Title: title, Base: a.Trace, Candidate: b.Trace, Budget: budget}
	ids := make(map[[32]byte]int)
	add := func(data []byte) int {
		hash := sha256.Sum256(data)
		if id, ok := ids[hash]; ok {
			return id
		}
		id := len(r.Images)
		ids[hash] = id
		r.Images = append(r.Images, data)
		return id
	}
	duration := max(a.Trace.Duration, b.Trace.Duration)
	grid := sampleGrid(a.Trace.Width, a.Trace.Height)
	base, cand := stream{frames: a.Frames, grid: grid}, stream{frames: b.Frames, grid: grid}
	for t := 0; ; {
		for _, s := range []*stream{&base, &cand} {
			if len(s.frames) > 0 && (s.current == nil || s.frames[0].T <= t) {
				f := s.frames[0]
				if err := s.advance(f); err != nil {
					return nil, fmt.Errorf("frame at %d ms: %w", t, err)
				}
				s.id = add(f.Data)
				s.frames = s.frames[1:]
			}
		}
		pct := changed(base.current, cand.current)
		r.Timeline = append(r.Timeline, model.Pair{T: t, Base: base.id, Candidate: cand.id, Pixels: pct})
		if t == duration {
			break
		}
		t = duration
		if len(base.frames) > 0 && len(cand.frames) > 0 {
			u, v := base.frames[0].T, cand.frames[0].T
			if max(u, v)-min(u, v) <= 6 && (len(base.frames) < 2 || base.frames[1].T > v) && (len(cand.frames) < 2 || cand.frames[1].T > u) {
				t = max(u, v)
				continue
			}
		}
		for _, s := range []*stream{&base, &cand} {
			if len(s.frames) > 0 {
				t = min(t, s.frames[0].T)
			}
		}
	}
	r.Summary = evaluate(r, base.flashes, cand.flashes)
	return r, nil
}

func sampleGrid(width, height int) image.Rectangle {
	scale := 320.0 / float64(max(width, height))
	return image.Rect(0, 0, max(1, int(math.Round(float64(width)*scale))), max(1, int(math.Round(float64(height)*scale))))
}

type stream struct {
	frames   []model.Frame
	grid     image.Rectangle
	current  *image.RGBA
	id       int
	detector flashDetector
	flashes  []model.Finding
}

func (s *stream) advance(f model.Frame) error {
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(f.Data))
	if err != nil {
		return err
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 4096 || cfg.Height > 4096 || cfg.Width*cfg.Height > 4000000 {
		return errors.New("invalid JPEG dimensions")
	}
	src, err := jpeg.Decode(bytes.NewReader(f.Data))
	if err != nil {
		return err
	}
	small := image.NewRGBA(s.grid)
	draw.ApproxBiLinear.Scale(small, small.Bounds(), src, src.Bounds(), draw.Src, nil)
	if s.current != nil {
		if event, ok := s.detector.observe(s.current, small, f.T); ok {
			s.flashes = append(s.flashes, event)
		}
	}
	s.current = small
	return nil
}

type shiftWindow struct {
	sum     float64
	largest model.Shift
}

// Report each session window that exceeds the baseline CLS by more than the
// budget. The page-level CLS remains the maximum, never the sum of windows.
func shiftWindows(shifts []model.Shift) []shiftWindow {
	var windows []shiftWindow
	var first, prev int
	for _, s := range shifts {
		if len(windows) == 0 || s.T-prev >= 1000 || s.T-first >= 5000 {
			first = s.T
			windows = append(windows, shiftWindow{})
		}
		window := &windows[len(windows)-1]
		window.sum += s.Value
		if s.Value > window.largest.Value {
			window.largest = s
		}
		prev = s.T
	}
	return windows
}

func metrics(t model.Trace, flashes int) (model.Metrics, []shiftWindow) {
	m := model.Metrics{Flickers: flashes}
	windows := shiftWindows(t.Shifts)
	for _, w := range windows {
		m.CLS = max(m.CLS, w.sum)
	}
	for _, l := range t.LongFrames {
		m.LoAF = max(m.LoAF, l.Duration)
	}
	return m, windows
}

func abs(n int) int { return max(n, -n) }

func evaluate(r *model.Report, a, b []model.Finding) model.Summary {
	base, _ := metrics(r.Base, len(a))
	cand, windows := metrics(r.Candidate, len(b))
	sum := model.Summary{Verdict: "pass", Base: base, Candidate: cand, Findings: []model.Finding{}}
	add := func(f model.Finding) { sum.Findings = append(sum.Findings, f); sum.Verdict = "fail" }
	for _, window := range windows {
		delta := window.sum - base.CLS
		if delta <= r.Budget.CLS {
			continue
		}
		peak := window.largest
		f := model.Finding{Type: "layout", T: peak.T, Value: delta}
		if len(peak.Sources) > 0 {
			f.Detail = peak.Sources[0].Selector
		}
		add(f)
	}
	limit := r.Budget.FrameLimit(base.LoAF)
	for _, slow := range r.Candidate.LongFrames {
		if slow.Duration <= limit {
			continue
		}
		f := model.Finding{Type: "long_frame", T: slow.T, End: slow.T + int(math.Round(slow.Duration)), Value: slow.Duration}
		if len(slow.Scripts) > 0 {
			s := slow.Scripts[0]
			f.Detail = s.Function
			if f.Detail == "" {
				f.Detail = s.Invoker
			}
			if s.URL != "" {
				f.Detail += " · " + path.Base(s.URL)
			}
		}
		add(f)
	}
	if len(b)-len(a) > r.Budget.Flickers {
		// Match common flashes first so the reported timestamps point at new ones.
		remaining := slices.Clone(b)
		for _, old := range a {
			closest := 0
			for i, f := range remaining {
				if math.Abs(float64(f.T-old.T)) < math.Abs(float64(remaining[closest].T-old.T)) {
					closest = i
				}
			}
			remaining = slices.Delete(remaining, closest, closest+1)
		}
		for _, f := range remaining {
			add(f)
		}
	}
	start := -1
	var worst model.Pair
	// Keep both budget signals, but group a visual excursion with the
	// coincident event instead of making reviewers inspect it twice.
	visual := func(end int) {
		for i := range sum.Findings {
			f := &sum.Findings[i]
			simultaneous := f.Type == "layout" && start >= f.T-15 && start <= f.T+60
			flash := f.Type == "flicker" && abs(f.T-start) <= 12 && abs(f.End-end) <= 12
			if f.Visual == nil && (simultaneous || flash) {
				f.Visual = &model.FindingVisual{Start: start, End: end, Peak: worst.Pixels}
				return
			}
		}
		add(model.Finding{Type: "visual", T: worst.T, End: end, Value: worst.Pixels})
	}
	for _, p := range r.Timeline {
		sum.Peak = max(sum.Peak, p.Pixels)
		sum.Final = p.Pixels
		if p.Pixels > r.Budget.Pixels {
			if start < 0 {
				start = p.T
				worst = p
			}
			if p.Pixels > worst.Pixels {
				worst = p
			}
		} else if start >= 0 {
			if p.T-start >= minVisualMS {
				visual(p.T)
			}
			start = -1
		}
	}
	if start >= 0 {
		visual(r.Timeline[len(r.Timeline)-1].T)
	}
	slices.SortStableFunc(sum.Findings, func(a, b model.Finding) int { return a.T - b.T })
	return sum
}
