# Using jankdiff

## Interaction flows

A flow is a JSON array. Replace `--click` with `--flow examples/flow.json` to wait for page initialization, open the bag, pause, then hover over checkout. Adjust selectors to match the app.

| Action | Fields | Behavior |
| --- | --- | --- |
| `click` | `selector` | Click the first visible CSS match |
| `type` | `selector`, `text` | Send keys to a field |
| `hover` | `selector` | Move the mouse to the element center |
| `scroll` | `y` | Scroll the window by a signed number of pixels |
| `wait` | `ms` | Pause from 1 to 30000 ms |

Use selectors that identify one visible element. jankdiff scrolls targets into view. Leading waits run before the first interaction. Relative timing starts at that interaction, or at navigation when there are no interactions. Each live side uses a new browser profile. Saved captures retain their own actions. Use the same flow when recording each side.

```sh
jankdiff diff --base http://localhost:3000 --cand http://localhost:3001 \
  --flow examples/flow.json --mobile --duration 2s --cpu-throttle 2 \
  --budget examples/budget.json --out jankdiff-out --title "Mobile checkout"
```

| Option | Default |
| --- | --- |
| `--duration` | 1.8 s after load or the final action, from 100 ms to 30 s |
| `--timeout` | 30 s for each live recording, including browser startup |
| `--mobile` | Off. Desktop is 960 × 600 and mobile is 390 × 844 |
| `--cpu-throttle` | 1, with slowdowns up to 20 |
| `--local-only` | Off. Limits page and frame document requests intercepted by Chrome, including redirects, to localhost and loopback IPs |
| `--browser` | Auto-detect a local Chromium-based browser |
| `--out` | `jankdiff-out`, replacing files with the same names |

For trusted local test apps, add `--local-only` to `capture` or `diff`. This checks document URLs. Scripts, API calls and other resources can still make network requests. Keep untrusted content out of the runner.

Keep the recording short. Each capture stops accepting frames at 480 paints or 48 MiB of JPEGs. jankdiff reports an error if it would have to truncate.

## Review files

`capture` writes `capture.json`. `diff` and `demo` produce four files.

| File | Use |
| --- | --- |
| `report.html` | Standalone viewer with the frames, timing data and controls embedded |
| `report.json` | Versioned report data with JPEGs stored once and referenced by index |
| `contact-sheet.png` | Six moments with baseline, candidate and changes stacked vertically |
| `summary.md` | Table and findings for review, also printed by `jankdiff pr --dir jankdiff-out` |

On Unix, jankdiff creates output files with owner-only access (mode `0600` before umask). Screenshots and page data can be sensitive. If a web server needs read access, review the recording and copy only the approved HTML with the appropriate permissions. On Windows, jankdiff retries a blocked file replacement for about a second. If it still fails, close other programs holding that file open and rerun.

The PR command only prints Markdown. Copy the text into a review when ready. The viewer works from disk. Select **CSS starts** in the footer to compare transition and animation starts and jump to a timestamp. Clipboard access depends on browser permissions.

| Key | Action |
| --- | --- |
| Space | Play or pause |
| Left / right | Step between sampled moments |
| F / N / P | First, next or previous finding |
| 1 / 2 / 3 / 4 | Side by side, wipe, blend or heatmap |
| 0 | Reset zoom |
| Home / End | First or last frame |
| ? | Shortcut list |

## Measurement

The browser probe records top-level layout shifts, long animation frames and CSS animation or transition starts. jankdiff acknowledges screencast events as they arrive, stores compressed frames and decodes them after capture.

- **Alignment.** Times are relative to the trigger. Navigation capture discards the previous document and holds the first recorded page image back to time zero. The replay cannot show the waiting period before this first paint. The comparison holds the latest paint from each run until a new one arrives. It pairs paints up to 6 ms apart to reduce timing noise and holds the shorter recording's last frame through the longer one.
- **Pixels.** The sampling grid preserves the viewport aspect ratio with a 320-pixel long edge. Desktop uses 320 × 200 and mobile uses 148 × 320. A pixel changes when any RGB channel differs by more than 28 levels. The viewer heatmap uses full JPEG resolution, so small highlights may differ from the headline percentage. Peak change includes brief spikes. The visual budget uses sustained differences and the final pair.
- **Flash.** A transition changing at least 8% of samples followed by a comparable return within 125 ms to within 2% of the original image counts as a flash. The same check runs independently on an 8 × 8 grid of regions with a 65% change threshold inside each region. This can catch a small flash while the rest of the screen moves. Returns on the same paint count once. The budget compares the counts.

  For a local return, jankdiff checks whether a matching patch moved through the region. More than half the tile must follow the same displacement across three images, with the source vacated and the destination changed. It checks half-tile steps up to two tiles per axis. Irregular movement, a spinner or timing jitter near 125 ms can still produce a finding. Replay the flagged interval to check. Visual excursions coinciding with a shift or flash can appear under that finding.
- **Layout.** The probe excludes changes with recent user input. The largest [layout shift session window](https://web.dev/articles/cls) in the recorded interval supplies the score. Each candidate window that exceeds the baseline score plus the budget gets its own finding at its largest shift. A shifted element is a lead for investigation. Check its siblings and ancestors as well.
- **Long frames.** The [Long Animation Frames API](https://developer.chrome.com/docs/web-platform/long-animation-frames) reports rendering updates over 50 ms. A zero here means none were reported. Each candidate frame above the effective limit gets a finding. By default the limit is absolute. To account for an existing slowdown, set `max_loaf_delta_ms` to a non-negative number in the budget file. The effective limit is the greater of `max_loaf_ms` and the baseline maximum plus this allowance. For example, with an 80 ms absolute limit, a 110 ms baseline and a 10 ms allowance, frames above 120 ms fail. The viewer shows the longest attributed script when available. Character offsets refer to the served source and may point into compiled bundles.

Use a stable viewport, test data, browser version and runner. Run an unchanged build twice to establish the amount of timing variation before setting a tight budget.

## GitHub Actions

On a Linux runner with Chrome, add this step after checking out the repository and starting both servers. On Ubuntu 24.04+ runners where AppArmor blocks Chrome's sandbox, run `sudo sysctl -w kernel.apparmor_restrict_unprivileged_userns=0` first. The local form assumes jankdiff is available at `./tools/jankdiff` in the workspace.

```yaml
- name: Review motion
  uses: ./tools/jankdiff
  with:
    base: http://127.0.0.1:3000
    candidate: http://127.0.0.1:3001
    click: '#buy'
    artifact: checkout-motion
```

The [composite action](../action.yml) builds from source with Go caching by default. Pass `executable` with an absolute path to a trusted prebuilt binary to skip Go setup and compilation. Set `local-only: 'true'` for loopback app documents. It uploads the report for seven days even on a budget failure, links the bundle in the job summary and exposes the link as `artifact-url`. Use `flow` in place of `click` for a JSON flow. `budget` accepts a JSON path. Use different artifact names for multiple comparisons. Keep page contents suitable for anyone with artifact access. No PR write permission is needed.

## Agent review

For a terminal-based agent, use the [skill](../skills/jankdiff/SKILL.md) or request `jankdiff diff ... --json`. To review an existing report over MCP, start a stdio server with `jankdiff mcp --dir jankdiff-out`. A client configuration with the CLI on PATH looks like this.

```json
{
  "mcpServers": {
    "jankdiff": {
      "command": "jankdiff",
      "args": ["mcp", "--dir", "/absolute/path/to/jankdiff-out"]
    }
  }
}
```

The server reads the configured `report.json` on every call. It can start before the first comparison. A missing or invalid report returns a tool error. Rerun the CLI with the same output directory and the next call reads the replacement. It offers three read-only tools.

- `summarize_diff` returns the metrics and findings.
- `inspect_jank` takes `ms` and returns nearby candidate layout sources, CSS animation starts and long frames.
- `compare_frames` takes `ms` and returns both screenshots. Use it only if the client may receive the screen contents.

The tools cannot open URLs, browse directories or start a recording. Use the CLI for live capture.
