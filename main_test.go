package main

import (
	"bytes"
	"encoding/json"
	"github.com/muhlisgursoy/jankdiff/internal/model"
	"image"
	"image/jpeg"
	"path/filepath"
	"testing"
)

func TestCompareSavedCaptures(t *testing.T) {
	var out bytes.Buffer
	if err := jpeg.Encode(&out, image.NewGray(image.Rect(0, 0, 32, 20)), nil); err != nil {
		t.Fatal(err)
	}
	r := model.Capture{Version: model.Version, Trace: model.Trace{Width: 32, Height: 20, Duration: 120}, Frames: []model.Frame{{Data: out.Bytes()}}}
	base, cand, dir := t.TempDir(), t.TempDir(), t.TempDir()
	if err := model.Write(filepath.Join(base, "capture.json"), &r); err != nil {
		t.Fatal(err)
	}
	for code := 0; code <= 1; code++ {
		if code == 1 {
			r.Trace.LongFrames = []model.LongFrame{{T: 10, Duration: 90}}
		}
		if err := model.Write(filepath.Join(cand, "capture.json"), &r); err != nil {
			t.Fatal(err)
		}
		var stdout bytes.Buffer
		status, err := run(t.Context(), []string{"diff", "--base", base, "--cand", cand, "--out", dir, "--json"}, &stdout)
		if err != nil || status != code || !json.Valid(stdout.Bytes()) || bytes.Contains(stdout.Bytes(), []byte("jpeg")) {
			t.Fatal(status, err, stdout.String())
		}
		stdout.Reset()
		status, err = run(t.Context(), []string{"pr", "--dir", dir}, &stdout)
		if err != nil || status != 0 || !bytes.Contains(stdout.Bytes(), []byte("jankdiff")) {
			t.Fatal(status, err)
		}
	}
}

func TestBadFlags(t *testing.T) {
	for _, args := range [][]string{{"diff"}, {"diff", "--flow", "bad", "--click", "#go"}, {"capture"}, {"demo", "--timeout", "-1s"}, {"missing"}} {
		status, err := run(t.Context(), args, &bytes.Buffer{})
		if status != 2 || err == nil {
			t.Fatalf("%v status %d error %v", args, status, err)
		}
	}
}
