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
	if len(c.Frames) == 0 || len(c.Frames) > 480 || c.Frames[0].T != 0 {
		return errors.New("expected 1 to 480 frames starting at 0 ms")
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
	base, cand := stream{frames: a.Frames}, stream{frames: b.Frames}
	for t := 0; ; {
		for _, s := range []*stream{&base, &cand} {
			if len(s.frames) > 0 && s.frames[0].T <= t {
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

type stream struct {
	frames         []model.Frame
	current, prior *image.RGBA
	id, changedAt  int
	flashes        []model.Finding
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
	small := image.NewRGBA(image.Rect(0, 0, 320, 200))
	draw.ApproxBiLinear.Scale(small, small.Bounds(), src, src.Bounds(), draw.Src, nil)
	if s.current != nil {
		delta := changed(s.current, small)
		if delta >= 8 {
			if s.prior != nil && f.T-s.changedAt <= maxFlashMS && changed(s.prior, small) < 2 {
				s.flashes = append(s.flashes, model.Finding{Type: "flicker", T: s.changedAt, End: f.T, Value: delta})
				s.prior = nil
			} else {
				s.prior = s.current
			}
			s.changedAt = f.T
		} else if delta >= 2 {
			s.prior = nil
		}
	}
	s.current = small
	return nil
}

func changed(a, b *image.RGBA) float64 {
	count := 0
	for i := 0; i < len(a.Pix); i += 4 {
		for j := i; j < i+3; j++ {
			d := int(a.Pix[j]) - int(b.Pix[j])
			if d > pixelTolerance || d < -pixelTolerance {
				count++
				break
			}
		}
	}
	pixels := a.Bounds().Dx() * a.Bounds().Dy()
	percent := 100 * float64(count) / float64(pixels)
	return math.Round(percent*100) / 100
}

// Use the largest layout-shift session window. A gap of one second or
// five seconds of total elapsed time starts another window.
func metrics(t model.Trace, flashes int) (model.Metrics, model.Shift, model.LongFrame) {
	m := model.Metrics{Flickers: flashes}
	var peak, largest model.Shift
	var slow model.LongFrame
	var first, prev int
	sum := 0.0
	for _, s := range t.Shifts {
		if s.T-prev >= 1000 || s.T-first >= 5000 {
			first = s.T
			sum = 0
			largest = model.Shift{}
		}
		if sum == 0 {
			first = s.T
		}
		sum += s.Value
		if s.Value > largest.Value {
			largest = s
		}
		if sum > m.CLS {
			m.CLS = sum
			peak = largest
		}
		prev = s.T
	}
	for _, l := range t.LongFrames {
		if l.Duration > m.LoAF {
			m.LoAF = l.Duration
			slow = l
		}
	}
	return m, peak, slow
}

func abs(n int) int { return max(n, -n) }

func evaluate(r *model.Report, a, b []model.Finding) model.Summary {
	base, _, _ := metrics(r.Base, len(a))
	cand, peak, slow := metrics(r.Candidate, len(b))
	sum := model.Summary{Verdict: "pass", Base: base, Candidate: cand, Findings: []model.Finding{}}
	add := func(f model.Finding) { sum.Findings = append(sum.Findings, f); sum.Verdict = "fail" }
	if delta := cand.CLS - base.CLS; delta > r.Budget.CLS {
		f := model.Finding{Type: "layout", T: peak.T, Value: delta}
		if len(peak.Sources) > 0 {
			f.Detail = peak.Sources[0].Selector
		}
		add(f)
	}
	if cand.LoAF > r.Budget.LoAF {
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
