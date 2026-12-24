// Command jankdiff compares two UI recordings in Chromium.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/muhlisgursoy/jankdiff/internal/agent"
	"github.com/muhlisgursoy/jankdiff/internal/capture"
	"github.com/muhlisgursoy/jankdiff/internal/demo"
	"github.com/muhlisgursoy/jankdiff/internal/diff"
	"github.com/muhlisgursoy/jankdiff/internal/model"
	"github.com/muhlisgursoy/jankdiff/internal/report"
)

const version = "0.1.0"
const usage = `jankdiff — catch UI regressions between screenshots

  jankdiff demo [--no-open]
  jankdiff diff --base URL|DIR --cand URL|DIR [--click SELECTOR | --flow FILE]
  jankdiff capture URL [--out DIR] [--flow FILE]
  jankdiff pr [--dir DIR]
  jankdiff mcp [--dir DIR]

Use a command with --help for options. Output goes to jankdiff-out by default.
Exit codes  0 pass or successful command   1 budget exceeded   2 runtime error`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code, err := run(ctx, os.Args[1:], os.Stdout)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "jankdiff:", err)
		code = 2
	}
	os.Exit(code)
}

func open(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", abs)
	case "darwin":
		cmd = exec.Command("open", abs)
	default:
		cmd = exec.Command("xdg-open", abs)
	}
	return cmd.Start()
}

func run(ctx context.Context, args []string, w io.Writer) (int, error) {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Fprintln(w, usage)
		return 0, nil
	}
	if args[0] == "version" || args[0] == "--version" {
		fmt.Fprintln(w, version)
		return 0, nil
	}
	cmd, args := args[0], args[1:]
	fs := flag.NewFlagSet("jankdiff "+cmd, flag.ContinueOnError)
	fs.SetOutput(w)
	if cmd == "mcp" || cmd == "pr" {
		dir := fs.String("dir", "jankdiff-out", "directory containing report.json")
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return 0, nil
			}
			return 2, err
		}
		if fs.NArg() != 0 {
			return 2, errors.New("unexpected argument")
		}
		path := filepath.Join(*dir, "report.json")
		if cmd == "mcp" {
			return 0, agent.Serve(ctx, path, version)
		}
		r, err := report.Read(path)
		if err != nil {
			return 2, err
		}
		_, err = fmt.Fprint(w, report.Markdown(r))
		return 0, err
	}
	if cmd != "diff" && cmd != "capture" && cmd != "demo" {
		return 2, fmt.Errorf("unknown command %q, see jankdiff --help", cmd)
	}
	var base, cand, flow, click, budgetPath, title, rawURL string
	var noOpen bool
	var opts capture.Options
	out := fs.String("out", "jankdiff-out", "output directory")
	machine := fs.Bool("json", false, "print a compact JSON summary")
	timeout := fs.Duration("timeout", 30*time.Second, "time limit per live capture")
	fs.StringVar(&opts.Browser, "browser", "", "path to Chrome, Chromium or Edge")
	fs.BoolVar(&opts.Mobile, "mobile", false, "use a 390 × 844 mobile viewport")
	fs.Float64Var(&opts.CPU, "cpu-throttle", 1, "CPU slowdown factor from 1 to 20")
	fs.DurationVar(&opts.Duration, "duration", 1800*time.Millisecond, "time to record after loading or the last action")
	if cmd != "demo" {
		fs.BoolVar(&opts.LocalOnly, "local-only", false, "restrict document URLs and redirects to loopback")
		fs.StringVar(&flow, "flow", "", "JSON array of interaction steps")
		fs.StringVar(&click, "click", "", "CSS selector to click after load")
	} else {
		fs.BoolVar(&noOpen, "no-open", false, "write the demo without opening the browser")
	}
	if cmd != "capture" {
		fs.StringVar(&budgetPath, "budget", "", "JSON file with budget overrides")
		fs.StringVar(&title, "title", "", "display name for this comparison")
	}
	if cmd == "diff" {
		fs.StringVar(&base, "base", "", "baseline URL or recording directory")
		fs.StringVar(&cand, "cand", "", "candidate URL or recording directory")
	}
	// FlagSet stops at the first positional argument. Resume after the
	// capture URL so flags work before, after, or on both sides of it.
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return 0, nil
			}
			return 2, err
		}
		if fs.NArg() == 0 {
			break
		}
		if cmd != "capture" || rawURL != "" || fs.Arg(0) == "" {
			return 2, fmt.Errorf("unexpected argument: %s", fs.Arg(0))
		}
		rawURL, args = fs.Arg(0), fs.Args()[1:]
	}
	if *timeout <= 0 {
		return 2, errors.New("timeout must be positive")
	}
	if click != "" && flow != "" {
		return 2, errors.New("choose one of --flow or --click")
	}
	if flow != "" {
		if err := model.Read(flow, &opts.Steps); err != nil {
			return 2, err
		}
	}
	if click != "" {
		opts.Steps = []capture.Step{{Action: "click", Selector: click}}
	}
	budget := model.DefaultBudget()
	if budgetPath != "" {
		if err := model.Read(budgetPath, &budget); err != nil {
			return 2, err
		}
	}
	if err := budget.Validate(); err != nil {
		return 2, err
	}
	if cmd == "demo" {
		srv := demo.Start()
		defer srv.Close()
		opts.Steps = demo.Flow()
		base, cand = srv.URL+"/base", srv.URL+"/candidate"
		if title == "" {
			title = "Checkout drawer"
		}
	}
	if title == "" {
		title = "Motion comparison"
	}
	record := func(source string) (model.Capture, error) {
		if !*machine {
			if u, err := url.Parse(source); err == nil && u.User == nil {
				fmt.Fprintln(w, "  Recording", u.Scheme+"://"+u.Host+u.EscapedPath())
			}
		}
		t, cancel := context.WithTimeout(ctx, *timeout)
		defer cancel()
		return capture.Run(t, source, opts)
	}
	if cmd == "capture" {
		if rawURL == "" {
			return 2, errors.New("usage: jankdiff capture URL [--out DIR]")
		}
		rec, err := record(rawURL)
		if err != nil {
			return 2, err
		}
		if err := os.MkdirAll(*out, 0755); err != nil {
			return 2, err
		}
		path := filepath.Join(*out, "capture.json")
		if err := model.Write(path, rec); err != nil {
			return 2, err
		}
		if *machine {
			return 0, json.NewEncoder(w).Encode(rec.Trace)
		}
		fmt.Fprintf(w, "  Saved %d frames to %s\n", len(rec.Frames), path)
		return 0, nil
	}
	if base == "" || cand == "" {
		return 2, errors.New("diff needs both --base and --cand")
	}
	load := func(source string) (model.Capture, error) {
		if strings.Contains(source, "://") {
			return record(source)
		}
		var rec model.Capture
		err := model.Read(filepath.Join(source, "capture.json"), &rec)
		return rec, err
	}
	a, err := load(base)
	if err != nil {
		return 2, fmt.Errorf("base: %w", err)
	}
	b, err := load(cand)
	if err != nil {
		return 2, fmt.Errorf("candidate: %w", err)
	}
	r, err := diff.Compare(a, b, budget, title)
	if err != nil {
		return 2, err
	}
	if err := report.Write(*out, r); err != nil {
		return 2, err
	}
	path := filepath.Join(*out, "report.html")
	s := r.Summary
	if *machine {
		if err := json.NewEncoder(w).Encode(s); err != nil {
			return 2, err
		}
	} else {
		fmt.Fprintf(w, "\n  %s  %s   %.2f%% peak difference · %.2f%% at rest\n", strings.ToUpper(s.Verdict), title, s.Peak, s.Final)
		for _, f := range s.Findings {
			fmt.Fprintf(w, "  %5d ms   %-22s %s\n", f.T, report.Describe(f), f.Detail)
		}
		fmt.Fprintf(w, "\n  Replay  %s\n", path)
		if cmd == "demo" {
			fmt.Fprintln(w, "  This demo contains intentional regressions.")
		}
	}
	if cmd == "demo" && !noOpen && !*machine {
		if err := open(path); err != nil {
			fmt.Fprintln(os.Stderr, "Open the report manually:", err)
		}
	}
	if s.Verdict == "fail" {
		return 1, nil
	}
	return 0, nil
}
