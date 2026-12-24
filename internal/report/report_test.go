package report

import (
	"bytes"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"image"
	"image/jpeg"
	"image/png"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/muhlisgursoy/jankdiff/internal/model"
)

func TestRendering(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 32, 20)), nil); err != nil {
		t.Fatal(err)
	}
	r := &model.Report{Version: model.Version, Title: "</script><script>bad()</script>\n|", Base: model.Trace{Width: 32, Height: 20},
		Timeline: []model.Pair{{T: 0}, {T: 500}}, Images: [][]byte{buf.Bytes()},
		Summary: model.Summary{Verdict: "fail", Findings: []model.Finding{{Type: "layout", T: 200, Detail: "#bag\n|"}}}}
	html, err := HTML(r)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(html, []byte("bad()</script>")) || bytes.Count(html, []byte("</script>")) != 2 || bytes.Contains(html, []byte("/*REPORT*/")) {
		t.Fatal("unsafe or missing payload")
	}
	dir := t.TempDir()
	if err := Write(dir, r); err != nil {
		t.Fatal(err)
	}
	again, err := Read(filepath.Join(dir, "report.json"))
	if err != nil {
		t.Fatal(err)
	}
	data, err := Sheet(again)
	if err != nil {
		t.Fatal(err)
	}
	im, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if im.Bounds().Dx() != 1540 || im.Bounds().Dy() != 605 {
		t.Fatal(im.Bounds())
	}
	md := Markdown(again)
	if strings.Contains(md, "#bag\n|") || !strings.Contains(md, "#bag") || !strings.Contains(md, "FAIL") {
		t.Fatal(md)
	}
	if At(again, 499).T != 0 || At(again, 500).T != 500 {
		t.Fatal("incorrect paint selection")
	}
}

func TestFitText(t *testing.T) {
	f := face(gobold.TTF, 27)
	defer f.Close()
	if got := fitText(f, "Checkout", 850); got != "Checkout" {
		t.Fatal(got)
	}
	for _, s := range []string{strings.Repeat("W", 200), strings.Repeat("é", 200), "first\nsecond" + strings.Repeat("p", 70)} {
		got := fitText(f, s, 418)
		if !utf8.ValidString(got) || !strings.HasSuffix(got, "...") || strings.Contains(got, "\n") || font.MeasureString(f, got).Ceil() > 418 {
			t.Fatalf("bad label %q", got)
		}
	}
}
