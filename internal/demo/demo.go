// Package demo serves the same storefront on two routes. Only one loads the regression script.
package demo

import (
	"embed"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/muhlisgursoy/jankdiff/internal/capture"
)

//go:embed shop.html drawer-metrics.js
var assets embed.FS

func Start() *httptest.Server {
	shop := string(mustRead("shop.html"))
	script := mustRead("drawer-metrics.js")
	mux := http.NewServeMux()
	mux.HandleFunc("/drawer-metrics.js", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		w.Write(script)
	})
	for _, route := range []string{"/base", "/candidate"} {
		content := shop
		if route == "/candidate" {
			content = strings.Replace(shop, "<!-- metrics -->", `<script src="/drawer-metrics.js"></script>`, 1)
		}
		mux.HandleFunc(route, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write([]byte(content))
		})
	}
	return httptest.NewServer(mux)
}

func mustRead(name string) []byte {
	b, err := assets.ReadFile(name)
	if err != nil {
		panic(err)
	}
	return b
}

func Flow() []capture.Step {
	return []capture.Step{{Action: "wait", MS: 100}, {Action: "click", Selector: "#buy"}}
}
