# jankdiff

**Same final screenshot. Three regressions.**

jankdiff runs the same interaction in two versions of your app and shows where they diverge. Catch a flash, a jumping checkout button, or a slow frame before the UI settles.

[![Two checkouts reach the same final frame. The candidate flashes, pushes the total offscreen, and stalls.](docs/preview.gif)](https://muhlisgursoy.github.io/jankdiff/)

[Open the interactive demo](https://muhlisgursoy.github.io/jankdiff/) · [See the six-frame comparison](docs/contact-sheet.png) · [Install the CLI](install.md#native-executable)

In the replay, press **F** to catch the flash, **N** to jump to the layout shift, then **4** to see the changed pixels.

In the [included recording](docs/contact-sheet.png), the backdrop flashed for **84 ms**, the order summary moved **227 px**, and Chrome recorded a **112.6 ms** frame in `recalcStickySummary()`. The final pixel difference was **0.00%**.

## Run it

**Try the replay first.** Open [the live interactive demo](https://muhlisgursoy.github.io/jankdiff/) — no installation required. You can also download and open [`docs/index.html`](install.md#replay-without-installing) offline.

To record a fresh run (requires a recent Chrome, Chromium or Edge — no Go required):

```sh
npx jankdiff demo
```

The demo starts a local storefront, opens `jankdiff-out/report.html` and **intentionally exits 1** when it catches the regressions. Add `--no-open` to keep the report on disk without opening a window.

Prefer no Node? Grab a [prebuilt binary](https://github.com/muhlisgursoy/jankdiff/releases/tag/v0.1.0), install with `go install github.com/muhlisgursoy/jankdiff@v0.1.0`, or run `go run . demo` from this checkout (Go 1.26+). For the commands below, use the installed `jankdiff` executable or prefix them with `npx`.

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

## Where does it fit?

| Question about the checkout | Check |
| --- | --- |
| Does the settled drawer match the expected image? | [Playwright `toHaveScreenshot()`](https://playwright.dev/docs/api/class-pageassertions) |
| Which viewport screenshots changed from the approved references? | [BackstopJS scenarios](https://github.com/garris/BackstopJS) |
| Which snapshot changes should the team approve for this build? | [Percy visual review](https://www.browserstack.com/docs/percy/visual-testing-workflows/baseline-management/overview) |
| Did the total jump, flash or stall while the drawer opened? | [jankdiff replay](https://muhlisgursoy.github.io/jankdiff/) |

## What fails the build?

| Check | Default limit |
| --- | --- |
| Layout shift | Candidate CLS exceeds the baseline by more than 0.03 |
| Long animation frame | Chrome reports a candidate frame longer than 80 ms |
| Flicker | Candidate has more brief flashes than the baseline |
| Visual difference | Over 4% of sampled pixels differ for 100 ms straight or at the end |

Edit [the example budgets](examples/budget.json) and pass `--budget examples/budget.json`. The CLI exits **0** within budget, **1** on a breach, and **2** on errors. `--json` prints a compact summary for scripts.

If the baseline already has slow frames, add `"max_loaf_delta_ms": 10` to allow 10 ms above its slowest frame. The effective limit is the higher of that value and the absolute budget.

## Review a fix

Use the [GitHub Action](docs/usage.md#github-actions) to attach the replay and contact sheet to a workflow run. For a coding agent, review the [skill](skills/jankdiff/SKILL.md) and install it with the [Skills CLI](https://github.com/vercel-labs/skills/blob/main/docs/commands.md):

```sh
npx skills add muhlisgursoy/jankdiff --skill jankdiff
```

The skill needs `jankdiff` on PATH. To let a client inspect a saved report, add this [MCP server](docs/usage.md#agent-review) to its configuration.

```json
{"mcpServers":{"jankdiff":{"command":"jankdiff","args":["mcp","--dir","/absolute/path/to/jankdiff-out"]}}}
```

Rerun the CLI after a fix. The next tool call reads the new report without restarting the server.

[How detection works](docs/usage.md#measurement) · [Contributing](CONTRIBUTING.md)

## Where to be careful

- Chrome can skip paints. Capture timing, hardware, fonts and dynamic data affect the result. Repeat a suspicious run against an unchanged build.
- The detector samples JPEGs. A matching result means no sampled changes above tolerance. Small, fast changes can slip through.
- jankdiff measures one top-level document per run. Use a separate recording for the destination of a full-page navigation.
- Reports contain screenshots and page metadata. Use test data and review artifacts before sharing them. The CLI sends no telemetry. The pages you open can make network requests.

[MIT](LICENSE)
