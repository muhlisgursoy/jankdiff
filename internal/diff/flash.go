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
			for j := i; j < i+3; j++ {
				d := int(a.Pix[j]) - int(b.Pix[j])
				if d > pixelTolerance || d < -pixelTolerance {
					count++
					break
				}
			}
		}
	}
	percent := 100 * float64(count) / float64(area.Dx()*area.Dy())
	return math.Round(percent*100) / 100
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

func (d *flashDetector) observe(a, b *image.RGBA, t int) (model.Finding, bool) {
	delta := changed(a, b)
	start, found := d.screen.observe(a, b, b.Bounds(), t, delta, 8)
	w, h := b.Rect.Dx(), b.Rect.Dy()
	if min(w, h) >= tiles {
		for i := range d.cells {
			x, y := i%tiles, i/tiles
			box := image.Rect(x*w/tiles, y*h/tiles, (x+1)*w/tiles, (y+1)*h/tiles)
			when, ok := d.cells[i].observe(a, b, box, t, changedIn(a, b, box), 65)
			if ok && !found {
				start, found = when, true
			}
		}
	}
	return model.Finding{Type: "flicker", T: start, End: t, Value: delta}, found
}
