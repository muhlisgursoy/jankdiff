//go:build e2e

package main

import (
	"bytes"
	"context"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/muhlisgursoy/jankdiff/internal/model"
)

func TestPageCapture(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<!doctype html><style>body{background:#b00000}</style><button id='go'>Go</button>"))
	})
	mux.HandleFunc("/redirect", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://example.invalid/", http.StatusFound)
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	for _, order := range []string{"before", "after", "mixed"} {
		t.Run(order, func(t *testing.T) {
			dir := t.TempDir()
			args := map[string][]string{
				"before": {"--out", dir, "--duration", "250ms", "--local-only", server.URL},
				"after":  {server.URL, "--out", dir, "--duration", "250ms", "--local-only"},
				"mixed":  {"--out", dir, server.URL, "--duration", "250ms", "--local-only"},
			}[order]
			code, err := run(t.Context(), append([]string{"capture"}, args...), &bytes.Buffer{})
			if err != nil || code != 0 {
				t.Fatalf("%s: %v", order, err)
			}
			var c model.Capture
			if err := model.Read(filepath.Join(dir, "capture.json"), &c); err != nil {
				t.Fatal(err)
			}
			if len(c.Frames) == 0 || c.Frames[0].T != 0 {
				t.Fatal("missing initial paint")
			}
			first, err := jpeg.Decode(bytes.NewReader(c.Frames[0].Data))
			if err != nil {
				t.Fatal(err)
			}
			red, green, blue, _ := first.At(100, 100).RGBA()
			if red < 30000 || green > 5000 || blue > 5000 {
				t.Fatalf("first frame did not show the page: RGB %d %d %d", red, green, blue)
			}
		})
	}
	t.Run("redirect", func(t *testing.T) {
		code, err := run(t.Context(), []string{"capture", server.URL + "/redirect", "--out", t.TempDir(), "--local-only", "--timeout", "5s"}, &bytes.Buffer{})
		if code != 2 || err == nil || !strings.Contains(err.Error(), "--local-only") {
			t.Fatalf("expected document restriction: %d %v", code, err)
		}
	})
	t.Run("cancel", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		timer := time.AfterFunc(1500*time.Millisecond, cancel)
		defer timer.Stop()
		start := time.Now()
		code, err := run(ctx, []string{"capture", server.URL, "--out", t.TempDir(), "--click", "#absent"}, &bytes.Buffer{})
		if code != 2 || err == nil || ctx.Err() == nil || time.Since(start) > 6*time.Second {
			t.Fatalf("cancellation: %d %v", code, err)
		}
	})
}
