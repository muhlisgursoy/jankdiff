package diff

import (
	"image"
	"math"

	"github.com/muhlisgursoy/jankdiff/internal/model"
)

func changed(a, b *image.RGBA) float64 { return changedIn(a, b, a.Bounds()) }

func changedIn(a, b *image.RGBA, area image.Rectangle) float64 {
	if area.Empty() {
		return 0
	}
	count := 0
	for y := area.Min.Y; y < area.Max.Y; y++ {
		start := a.PixOffset(area.Min.X, y)
		for i := start; i < start+4*area.Dx(); i += 4 {
			if different(a.Pix, i, b.Pix, i) {
				count++
			}
		}
	}
	percent := 100 * float64(count) / float64(area.Dx()*area.Dy())
	return math.Round(percent*100) / 100
}

func different(a []byte, i int, b []byte, j int) bool {
	for channel := range 3 {
		if abs(int(a[i+channel])-int(b[j+channel])) > pixelTolerance {
			return true
		}
	}
	return false
}

// A tile can return to its previous image while the rest of the page is
// animating. Track independent A-B-A candidates and collapse simultaneous
// returns into one event, preferring the whole-frame measurement.
const tiles = 8

type flashDetector struct {
	screen region
	cells  [tiles * tiles]region
}

type region struct {
	before *image.RGBA
	start  int
}

func (r *region) observe(a, b *image.RGBA, area image.Rectangle, t int, delta, threshold float64) (int, bool) {
	if r.before != nil && t-r.start > maxFlashMS {
		r.before = nil
	}
	if delta >= threshold {
		if r.before != nil && changedIn(r.before, b, area) < 2 {
			r.before = nil
			return r.start, true
		}
		r.before = a
		r.start = t
	} else if delta >= 2 {
		r.before = nil
	}
	return 0, false
}

// crossesTile looks for the same foreground arriving from one side and
// continuing out the other. Require the source to clear and destination to
// change, so a blink between two stationary lookalikes still counts.
func crossesTile(before, middle, after *image.RGBA, box image.Rectangle) bool {
	// Search in half-tile steps, up to two tiles along either axis.
	for dy := -4; dy <= 4; dy++ {
		for dx := -4; dx <= 4; dx++ {
			step := image.Pt(dx*box.Dx()/2, dy*box.Dy()/2)
			if step == (image.Point{}) || !box.Sub(step).In(before.Rect) || !box.Add(step).In(after.Rect) {
				continue
			}
			if followsStep(before, middle, after, box, step) {
				return true
			}
		}
	}
	return false
}

func followsStep(before, middle, after *image.RGBA, box image.Rectangle, step image.Point) bool {
	offset := step.Y*middle.Stride + step.X*4
	// A strict majority must agree. Stop once either side has enough votes.
	needed := box.Dx()*box.Dy()/2 + 1
	for y := box.Min.Y; y < box.Max.Y; y++ {
		start := middle.PixOffset(box.Min.X, y)
		for i := start; i < start+4*box.Dx(); i += 4 {
			if different(middle.Pix, i, before.Pix, i) &&
				!different(middle.Pix, i, before.Pix, i-offset) &&
				!different(middle.Pix, i, after.Pix, i+offset) &&
				different(before.Pix, i-offset, middle.Pix, i-offset) &&
				different(after.Pix, i+offset, middle.Pix, i+offset) {
				needed--
			}
		}
		if needed <= 0 {
			return true
		}
		if needed > (box.Max.Y-y-1)*box.Dx() {
			return false
		}
	}
	return false
}

func (d *flashDetector) observe(a, b *image.RGBA, t int) (model.Finding, bool) {
	delta := changed(a, b)
	start, found := d.screen.observe(a, b, b.Bounds(), t, delta, 8)
	w, h := b.Rect.Dx(), b.Rect.Dy()
	if min(w, h) >= tiles {
		for i := range d.cells {
			x, y := i%tiles, i/tiles
			box := image.Rect(x*w/tiles, y*h/tiles, (x+1)*w/tiles, (y+1)*h/tiles)
			before := d.cells[i].before
			when, ok := d.cells[i].observe(a, b, box, t, changedIn(a, b, box), 65)
			if ok && !found && !crossesTile(before, a, b, box) {
				start, found = when, true
			}
		}
	}
	return model.Finding{Type: "flicker", T: start, End: t, Value: delta}, found
}
