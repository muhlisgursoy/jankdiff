# jankdiff

**Same final screenshot. Three regressions.**

jankdiff runs the same interaction in two versions of your app and shows where they diverge. Catch a flash, a jumping checkout button, or a slow frame before the UI settles.

[![Two checkouts reach the same final frame. The candidate flashes, pushes the total offscreen, and stalls.](docs/preview.gif)](docs/index.html)

**Try it without installing anything.** Download [the standalone replay](docs/index.html) and open it in a browser. Press **F** to catch the flash, **N** to jump to the layout shift, then **4** to see the changed pixels.

In the [included recording](docs/contact-sheet.png), the backdrop flashed for **84 ms**, the order summary moved **227 px**, and Chrome recorded a **112.6 ms** frame in `recalcStickySummary()`. The final pixel difference was **0.00%**.

## Run it

Live capture needs a recent Chrome, Chromium, or Edge. The demo runs a deliberately broken storefront on loopback. It needs no account, keys, or external service.

From a checkout with Go 1.26 or later, run

```sh
go run . demo
```

The demo **intentionally exits 1** and opens the report. Use `--no-open` in a terminal-only environment. To install the command from this checkout, run `go install .` and put the Go bin directory on your PATH. A prebuilt executable runs without Go.

## Compare your own app

Start two builds with the same test data. Point jankdiff at the same interaction on each.

```sh
jankdiff diff --base http://localhost:3000 --cand http://localhost:3001 --click '#buy'
```

Open `jankdiff-out/report.html`. Drag the playhead, wipe between runs, or jump to a finding. Copy the Markdown summary or save the current pair as a PNG. The whole replay travels in one HTML file.

**Only one build running at a time?** Save the first recording, switch branches, then compare it with the new build.

```sh
jankdiff capture http://localhost:3000 --click '#buy' --out baseline
# Switch branches and restart the app.
jankdiff diff --base baseline --cand http://localhost:3000 --click '#buy'
```

Omit `--click` to compare page loads. For longer interactions, use a [JSON flow](docs/usage.md#interaction-flows). Both sides can also be saved recordings, so a comparison can run without a browser.

## What fails the build?

| Check | Default limit |
| --- | --- |
| Layout shift | Candidate CLS exceeds the baseline by more than 0.03 |
| Long animation frame | Chrome reports a candidate frame longer than 80 ms |
| Flicker | Candidate has more brief flashes than the baseline |
| Visual difference | Over 4% of sampled pixels differ for 100 ms straight or at the end |

Edit [the example budgets](examples/budget.json) and pass `--budget examples/budget.json`. The CLI exits **0** within budget, **1** on a breach, and **2** on errors. `--json` prints a compact summary for scripts.

[GitHub Actions](docs/usage.md#github-actions) · [Read-only MCP tools](docs/usage.md#agent-review) · [Agent skill](skills/jankdiff/SKILL.md) · [How detection works](docs/usage.md#measurement) · [Contributing](CONTRIBUTING.md)

## Where to be careful

- Chrome can skip paints. Capture timing, hardware, fonts and dynamic data affect the result. Repeat a suspicious run against an unchanged build.
- The detector samples JPEGs. A matching result means no sampled changes above tolerance. Small, fast changes can slip through.
- jankdiff measures one top-level document per run. Use a separate recording for the destination of a full-page navigation.
- Reports contain screenshots and page metadata. Use test data and review artifacts before sharing them. The CLI sends no telemetry. The pages you open can make network requests.

[MIT](LICENSE)
