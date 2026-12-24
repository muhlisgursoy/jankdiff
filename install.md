# Run jankdiff

## Replay without installing

Open [the hosted interactive demo](https://muhlisgursoy.github.io/jankdiff/) directly in your browser, or open `docs/index.html` from disk. It contains an entire recorded checkout comparison, including the screenshots, and works offline.

If you are browsing the source on GitHub, open [the replay file](docs/index.html) and choose **Download raw file**. Open the downloaded HTML locally. The GitHub file preview only shows the source. A release bundle contains the same recording as `jankdiff-demo.html`.

Press **F** for the flash, **N** for the layout shift and **End** for the matching final images. [The contact sheet](docs/contact-sheet.png) shows six moments without running JavaScript.

## Native executable

Live capture needs an installed Chrome, Chromium or Edge. Use `--browser` if the executable is in a nonstandard location. Comparing saved recordings also works without a browser.

Choose the ZIP that matches your OS and CPU from the [v0.1.0 release](https://github.com/muhlisgursoy/jankdiff/releases/tag/v0.1.0) (or `dist/` when built locally).

| System | Intel or AMD x64 | ARM64 |
| --- | --- | --- |
| Windows | `jankdiff-windows-amd64.zip` | `jankdiff-windows-arm64.zip` |
| macOS | `jankdiff-darwin-amd64.zip` | `jankdiff-darwin-arm64.zip` |
| Linux | `jankdiff-linux-amd64.zip` | `jankdiff-linux-arm64.zip` |

Verify the archive against `SHA256SUMS`. Extract it, then run `./jankdiff demo` on Linux or macOS, or `.\jankdiff.exe demo` in PowerShell. Move the executable to a directory on PATH to use it from any project.

## npm (zero Go setup)

The published `jankdiff` package includes all six native programs (Node 18+, no postinstall scripts, no runtime dependencies):

```sh
npx jankdiff demo
```

For offline use with the release tarball (`jankdiff-0.1.0.tgz`), run:

```sh
npx --offline --yes ./jankdiff-0.1.0.tgz demo
```

For a saved comparison use `diff --base baseline --cand candidate` in place of `demo`.

## Build from source

With Go 1.26 or later, install the released CLI with `go install github.com/muhlisgursoy/jankdiff@v0.1.0`, or run `go install .` from the repository root. Add your Go bin directory to PATH and run `jankdiff demo`. To generate the release archives and npm bundle locally, see [the build instructions](CONTRIBUTING.md#build-archives).

The demo intentionally exits 1 because it contains regressions. Use `--no-open` to write the report without opening a browser window. See [usage](docs/usage.md) for flows, thresholds and CI.
