// Package capture records a single document in a fresh headless browser.
package capture

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"slices"
	"sync"
	"time"

	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/page"
	c "github.com/chromedp/chromedp"
	"github.com/muhlisgursoy/jankdiff/internal/model"
)

//go:embed probe.js
var probe string

type Options struct {
	Browser  string
	Mobile   bool
	CPU      float64
	Duration time.Duration
	Steps    []Step
}

type Step struct {
	Action   string `json:"action"`
	Selector string `json:"selector,omitempty"`
	Text     string `json:"text,omitempty"`
	MS       int    `json:"ms,omitempty"`
	Y        int    `json:"y,omitempty"`
}

func (s Step) validate() error {
	switch s.Action {
	case "wait":
		if s.MS < 1 || s.MS > 30000 {
			return errors.New("wait needs ms between 1 and 30000")
		}
	case "scroll":
		if s.Y == 0 {
			return errors.New("scroll needs a nonzero y distance")
		}
	case "click", "hover", "type":
		if s.Selector == "" {
			return fmt.Errorf("%s needs a CSS selector", s.Action)
		}
	default:
		return fmt.Errorf("unknown action %q", s.Action)
	}
	return nil
}

func (s Step) run(ctx context.Context) error {
	sel := c.CSS(s.Selector)
	switch s.Action {
	case "click":
		return c.Do(ctx, c.Click(sel))
	case "type":
		return c.Do(ctx, c.SendKeys(sel, s.Text))
	case "hover":
		q, _ := json.Marshal(s.Selector)
		xy, err := c.Run(ctx, c.Evaluate[[]float64](`(()=>{const r=document.querySelector(`+string(q)+`).getBoundingClientRect();return [r.x+r.width/2,r.y+r.height/2]})()`))
		if err != nil {
			return err
		}
		return c.Do(ctx, c.MouseEvent(c.MouseMoved, xy[0], xy[1]))
	case "scroll":
		_, err := c.Run(ctx, c.Evaluate[bool](fmt.Sprintf("(window.scrollBy(0,%d),true)", s.Y)))
		return err
	default:
		return c.Do(ctx, c.Sleep(time.Duration(s.MS)*time.Millisecond))
	}
}

type recording struct {
	mu     sync.Mutex
	frames []model.Frame
	bytes  int
	err    error
	ready  chan struct{}
}

func (r *recording) fail(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.err == nil {
		r.err = err
	}
}

func (r *recording) listen(ctx context.Context) error {
	return c.Listen(ctx, func(ev any) {
		f, ok := ev.(*page.EventScreencastFrame)
		if !ok {
			return
		}
		// A listener runs on the CDP reader. Never wait for a reply on that goroutine.
		go func() {
			if _, err := c.Call(ctx, page.ScreencastFrameAck, page.ScreencastFrameAckParams{SessionID: f.SessionID}); err != nil && ctx.Err() == nil {
				r.fail(err)
			}
		}()
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.err != nil {
			return
		}
		r.bytes += len(f.Data)
		if r.bytes > 48<<20 || len(r.frames) >= 480 {
			r.err = errors.New("capture exceeds 480 frames or 48 MiB, shorten the flow")
			return
		}
		if f.Metadata == nil || f.Metadata.Timestamp == 0 {
			r.err = errors.New("missing frame timestamp")
			return
		}
		r.frames = append(r.frames, model.Frame{T: int(math.Round(f.Metadata.Timestamp.Float64() * 1000)), Data: f.Data})
		if len(r.frames) == 1 {
			close(r.ready)
		}
	})
}

func (r *recording) start(ctx context.Context) error {
	quality := int64(90)
	_, err := c.Call(ctx, page.StartScreencast, page.StartScreencastParams{Format: page.StartScreencastFormatJpeg, Quality: &quality, EveryNthFrame: 1})
	if err != nil {
		return err
	}
	select {
	case <-r.ready:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(3 * time.Second):
		return errors.New("browser did not deliver an initial frame")
	}
}

func (r *recording) finish(epoch float64, duration int) ([]model.Frame, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.err != nil {
		return nil, r.err
	}
	frames := slices.Clone(r.frames)
	slices.SortStableFunc(frames, func(a, b model.Frame) int { return a.T - b.T })
	var out []model.Frame
	for _, f := range frames {
		f.T = max(0, f.T-int(math.Round(epoch)))
		if f.T > duration {
			continue
		}
		if n := len(out); n > 0 && f.T == out[n-1].T {
			out[n-1] = f
		} else {
			out = append(out, f)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("browser delivered no usable frames")
	}
	return out, nil
}

func Run(parent context.Context, rawURL string, opts Options) (model.Capture, error) {
	var result model.Capture
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return result, errors.New("expected an HTTP(S) URL without user info")
	}
	interactive := false
	for i, s := range opts.Steps {
		if err := s.validate(); err != nil {
			return result, fmt.Errorf("step %d: %w", i+1, err)
		}
		if s.Action != "wait" {
			interactive = true
		}
	}
	if opts.Duration < 100*time.Millisecond || opts.Duration > 30*time.Second || opts.CPU < 1 || opts.CPU > 20 || math.IsNaN(opts.CPU) {
		return result, errors.New("use a duration of 100ms to 30s and CPU throttle of 1 to 20")
	}
	flags := slices.Clone(c.DefaultExecAllocatorOptions[:])
	if opts.Browser != "" {
		flags = append(flags, c.ExecPath(opts.Browser))
	}
	alloc, free := c.NewExecAllocator(parent, flags...)
	defer free()
	ctx, cancel := c.NewContext(alloc)
	defer cancel()
	width, height := 960, 600
	var emu []c.EmulateViewportOption
	if opts.Mobile {
		width, height = 390, 844
		emu = []c.EmulateViewportOption{c.EmulateMobile, c.EmulatePortrait}
	}
	if err := c.Do(ctx, c.EmulateViewport(int64(width), int64(height), emu...)); err != nil {
		return result, fmt.Errorf("launch Chromium (try --browser): %w", err)
	}
	defer func() {
		closeCtx, stop := context.WithTimeout(ctx, 2*time.Second)
		defer stop()
		_ = c.Cancel(closeCtx)
	}()
	version, err := c.CallBrowser(ctx, browser.GetVersion, cdp.Empty{})
	if err != nil {
		return result, err
	}
	if _, err := c.Call(ctx, emulation.SetCPUThrottlingRate, emulation.SetCPUThrottlingRateParams{Rate: opts.CPU}); err != nil {
		return result, err
	}
	if _, err := c.Call(ctx, page.AddScriptToEvaluateOnNewDocument, page.AddScriptToEvaluateOnNewDocumentParams{Source: probe}); err != nil {
		return result, err
	}
	rec := &recording{ready: make(chan struct{})}
	if err := rec.listen(ctx); err != nil {
		return result, err
	}
	if !interactive {
		if err := rec.start(ctx); err != nil {
			return result, err
		}
	}
	response, err := c.Run(ctx, c.NavigateResponse(rawURL))
	if err != nil {
		return result, err
	}
	if response == nil || response.Status >= 400 {
		return result, fmt.Errorf("%s: navigation failed, check URL and HTTP status", u.Host)
	}
	started := false
	trigger := "navigation"
	for i, s := range opts.Steps {
		if s.Selector != "" {
			sel := c.CSS(s.Selector)
			if err = c.Do(ctx, c.WaitVisible(sel), c.ScrollIntoView(sel)); err != nil {
				return result, fmt.Errorf("step %d (%s): %w", i+1, s.Selector, err)
			}
		}
		if !started && s.Action != "wait" {
			if err := rec.start(ctx); err != nil {
				return result, err
			}
			event := map[string]string{"click": "click", "type": "keydown", "hover": "mousemove"}[s.Action]
			if _, err := c.Run(ctx, c.Evaluate[bool](`(window.__jankdiff.start("`+event+`"),true)`)); err != nil {
				return result, err
			}
			trigger = s.Action + " " + s.Selector
			if s.Action == "scroll" {
				trigger = fmt.Sprintf("scroll %d", s.Y)
			}
			started = true
		}
		if err := s.run(ctx); err != nil {
			return result, fmt.Errorf("step %d (%s): %w", i+1, s.Action, err)
		}
	}
	if err = c.Do(ctx, c.Sleep(opts.Duration)); err != nil {
		return result, err
	}
	if _, err = c.Call(ctx, page.StopScreencast, cdp.Empty{}); err != nil {
		return result, err
	}
	type sample struct {
		Epoch     float64     `json:"epoch"`
		Started   bool        `json:"started"`
		Supported bool        `json:"supported"`
		Trace     model.Trace `json:"trace"`
	}
	data, err := c.Run(ctx, c.Evaluate[sample]("window.__jankdiff.read()"))
	if err != nil {
		return result, err
	}
	if !data.Supported {
		return result, errors.New("browser lacks long-animation-frame or layout-shift, try a recent Chrome")
	}
	if interactive && !data.Started {
		return result, errors.New("flow navigated away from the initial document, record each page separately")
	}
	frames, err := rec.finish(data.Epoch, data.Trace.Duration)
	if err != nil {
		return result, err
	}
	if !interactive && len(frames) < 2 {
		return result, errors.New("no page frames received after navigation")
	}
	t := data.Trace
	u.RawQuery = ""
	u.Fragment = ""
	u.ForceQuery = false
	t.URL = u.String()
	t.Browser = version.Product
	t.Width = width
	t.Height = height
	t.Trigger = trigger
	return model.Capture{Version: model.Version, Trace: t, Frames: frames}, nil
}
