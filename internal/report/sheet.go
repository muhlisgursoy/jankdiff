package report

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"slices"
	"strings"

	"github.com/muhlisgursoy/jankdiff/internal/model"
	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

func face(data []byte, size float64) font.Face {
	f, err := opentype.Parse(data)
	if err != nil {
		panic(err)
	}
	v, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		panic(err)
	}
	return v
}

// Truncate by measured glyph width, keeping text inside its allocated space.
func fitText(f font.Face, s string, width int) string {
	s = strings.NewReplacer("\r", " ", "\n", " ", "\t", " ").Replace(s)
	const suffix = "..."
	limit := fixed.I(width)
	ellipsis := font.MeasureString(f, suffix)
	var advance fixed.Int26_6
	var prev rune
	cut := 0
	for i, ch := range s {
		if i > 0 {
			advance += f.Kern(prev, ch)
		}
		dx, _ := f.GlyphAdvance(ch)
		advance += dx
		if advance > limit {
			return s[:cut] + suffix
		}
		if advance+ellipsis <= limit {
			cut = i + len(string(ch))
		}
		prev = ch
	}
	return s
}

// Choose the six moments from the actual recording, including the first and
// last frame and prioritizing the first four distinct findings.
func moments(r *model.Report) []int {
	end := r.Timeline[len(r.Timeline)-1].T
	times := []int{0, end}
	for _, f := range r.Summary.Findings {
		t := min(f.T, end)
		if f.Type == "layout" {
			t = min(end, t+45)
		}
		if !slices.Contains(times, t) {
			times = append(times, t)
		}
		if len(times) == 6 {
			break
		}
	}
	slices.Sort(times)
	if len(times) < 6 && times[1] > 100 {
		times = slices.Insert(times, 1, times[1]/3)
	}
	for len(times) < 6 {
		i := 1
		for j := 2; j < len(times); j++ {
			if times[j]-times[j-1] > times[i]-times[i-1] {
				i = j
			}
		}
		times = slices.Insert(times, i, (times[i]+times[i-1])/2)
	}
	return times
}

func Sheet(r *model.Report) ([]byte, error) {
	const w = 230
	h := int(float64(w) * float64(r.Base.Height) / float64(max(1, r.Base.Width)))
	h = min(520, max(80, h))
	canvas := image.NewRGBA(image.Rect(0, 0, 1540, 176+3*h))
	bg := color.RGBA{15, 17, 22, 255}
	fg := color.RGBA{239, 242, 249, 255}
	dim := color.RGBA{163, 171, 188, 255}
	mint := color.RGBA{99, 231, 195, 255}
	red := color.RGBA{255, 104, 99, 255}
	draw.Draw(canvas, canvas.Bounds(), image.NewUniform(bg), image.Point{}, draw.Src)
	heading, mono := face(gobold.TTF, 27), face(gomono.TTF, 16)
	defer heading.Close()
	defer mono.Close()
	text := func(x, y int, face font.Face, c color.Color, s string) {
		d := font.Drawer{Dst: canvas, Src: image.NewUniform(c), Face: face, Dot: fixed.P(x, y)}
		d.DrawString(s)
	}
	text(23, 40, heading, mint, "jankdiff")
	text(156, 40, heading, fg, fitText(heading, r.Title, 850))
	text(1030, 38, mono, fg, fmt.Sprintf("%.2f%% peak    %.2f%% final    %d findings", r.Summary.Peak, r.Summary.Final, len(r.Summary.Findings)))
	for i, s := range []string{"Base", "Candidate", "Changes"} {
		text(20, 102+i*(h+9)+h/2, mono, []color.Color{mint, fg, red}[i], s)
	}
	for col, t := range moments(r) {
		x := 120 + col*(w+7)
		p := At(r, t)
		c := dim
		if p.Pixels > r.Budget.Pixels {
			c = red
		}
		text(x, 81, mono, fg, fmt.Sprintf("%d ms", t))
		text(x+135, 81, mono, c, fmt.Sprintf("%6.2f%%", p.Pixels))
		for row, id := range []int{p.Base, p.Candidate} {
			cfg, err := jpeg.DecodeConfig(bytes.NewReader(r.Images[id]))
			if err != nil || cfg.Width*cfg.Height > 4000000 {
				return nil, fmt.Errorf("invalid image %d", id)
			}
			src, err := jpeg.Decode(bytes.NewReader(r.Images[id]))
			if err != nil {
				return nil, err
			}
			y := 98 + row*(h+9)
			draw.CatmullRom.Scale(canvas, image.Rect(x, y, x+w, y+h), src, src.Bounds(), draw.Src, nil)
		}
		for u := x; u < x+w; u++ {
			for v := 98; v < 98+h; v++ {
				a, b := canvas.RGBAAt(u, v), canvas.RGBAAt(u, v+h+9)
				near := func(x, y uint8) bool { return int(x)-int(y) <= 28 && int(y)-int(x) <= 28 }
				delta := red
				if near(a.R, b.R) && near(a.G, b.G) && near(a.B, b.B) {
					l := b.G / 5
					delta = color.RGBA{l + 10, l + 13, l + 20, 255}
				}
				canvas.SetRGBA(u, v+2*(h+9), delta)
			}
		}
	}
	text(20, canvas.Bounds().Dy()-21, mono, dim, "github.com/muhlisgursoy/jankdiff")
	text(1100, canvas.Bounds().Dy()-21, mono, dim, fitText(mono, "Trigger  "+r.Base.Trigger, 418))
	var buf bytes.Buffer
	err := png.Encode(&buf, canvas)
	return buf.Bytes(), err
}
