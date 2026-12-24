# Contributing

A small HTML reproduction helps most. Include the browser version, OS, flow, budgets and the time where you see the problem. Use synthetic data. Inspect screenshots and metadata before attaching a report.

## Local checks

Go 1.26 or later builds the CLI. Use a recent Chrome for the live tests. Race tests need a compatible C compiler.

```sh
go build -o bin/jankdiff .
go vet ./...
go test -race -count=1 ./...
go test -tags e2e -count=1 -p 1 -v . ./internal/demo
```

The live test compares the checkout against a broken build and a separate clean capture. Exact timings vary by machine.

The viewer ships as embedded HTML, CSS and JavaScript. To check a regenerated demo, run `jankdiff demo --no-open` and expect exit 1. Install Python Playwright and run `python scripts/viewer_test.py` with Chrome installed. It checks the offline file, shortcuts, wipe, export and responsive widths.

## Refresh the example

Keep the recorded example stable across routine test runs. When intentionally refreshing it, copy the new demo's `report.html` to `docs/index.html` and `contact-sheet.png` to `docs/contact-sheet.png`. Check the recorded measurements in the README. Run `python scripts/preview.py` with Playwright, Chrome and FFmpeg to render the README animation from the actual report.

## Build archives

`python scripts/release.py` cross-compiles for Windows, macOS and Linux on amd64 and arm64. The archives include licenses. The script also writes the demo HTML and SHA-256 checksums to `dist/`. Add `--npm` to generate the offline npm bundle too. Python writes an npm-compatible archive with explicit Unix executable permissions, including on Windows. Check the result with `npx --offline --yes ./dist/jankdiff-0.1.0.tgz version`. All outputs remain local.
