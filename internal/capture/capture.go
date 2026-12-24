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
	Browser   string
	Mobile    bool
	LocalOnly bool
	CPU       float64
	Duration  time.Duration
	Steps     []Step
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
		xy, err := c.Run(ctx, c.Evaluate[[]float64](`(()=>{const r=document.querySelector(`+string(q)+`)?.getBoundingClientRect();return r && r.width && r.height ? [r.x+r.width/2,r.y+r.height/2] : []})()`))
		if err != nil {
			return err
		}
		if len(xy) != 2 {
			return fmt.Errorf("hover target %q disappeared or has no visible bounds", s.Selector)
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
	mu               sync.Mutex
	frames           []model.Frame
	bytes            int
	err              error
	ready            chan struct{}
	awaitingDocument bool
	closing          bool
	acks             sync.WaitGroup
}

func (r *recording) fail(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.err == nil {
		r.err = err
	}
}

// Freeze admission under the same lock as Add, then drain any outstanding
// acknowledgements before StopScreencast or browser teardown.
func (r *recording) drain() {
	r.mu.Lock()
	r.closing = true
	r.mu.Unlock()
	r.acks.Wait()
}

func (r *recording) listen(ctx context.Context) error {
	return c.Listen(ctx, func(ev any) {
		switch e := ev.(type) {
		case *page.EventFrameNavigated:
			if e.Frame != nil && e.Frame.ParentID == "" && e.Frame.URL != "about:blank" {
				r.mu.Lock()
				r.awaitingDocument = false
				r.mu.Unlock()
			}
		case *page.EventScreencastFrame:
			r.accept(e, func(id int64) error {
				_, err := c.Call(ctx, page.ScreencastFrameAck, page.ScreencastFrameAckParams{SessionID: id})
				return err
			})
		}
	})
}

func (r *recording) accept(f *page.EventScreencastFrame, ack func(int64) error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closing {
		return
	}
	// Listen runs on the CDP reader. An acknowledgement must not block it.
	r.acks.Go(func() {
		if err := ack(f.SessionID); err != nil {
			r.fail(fmt.Errorf("acknowledge frame: %w", err))
		}
	})
	if r.ready != nil {
		select {
		case <-r.ready:
		default:
			close(r.ready)
		}
	}
	// A screencast for a navigation starts before the new document exists.
	// Acknowledge the previous document's paints without keeping any of them.
	if r.awaitingDocument || r.err != nil {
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

func (r *recording) finish(epoch float64, duration, earliest int) ([]model.Frame, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.err != nil {
		return nil, r.err
	}
	frames := slices.Clone(r.frames)
	slices.SortStableFunc(frames, func(a, b model.Frame) int { return a.T - b.T })
	var out []model.Frame
	for _, f := range frames {
		relative := f.T - int(math.Round(epoch))
		if earliest >= 0 && relative < earliest {
			continue
		}
		f.T = max(0, relative)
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
	// Hold the first actual image back to the origin without shifting later
	// paints or the event clock. There is no earlier page image to compare.
	out[0].T = 0
	return out, nil
}

func Run(parent context.Context, rawURL string, opts Options) (model.Capture, error) {
	var result model.Capture
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return result, errors.New("expected an HTTP(S) URL without user info")
	}
	if opts.LocalOnly && !localDocument(u) {
		return result, errLocalDocument
	}
	if err := parent.Err(); err != nil {
		return result, err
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
	// Chrome binds the process lifetime to its first Do context. Keep that
	// context alive during graceful shutdown, but make startup cancellable too.
	life, terminate := context.WithCancel(context.WithoutCancel(parent))
	defer terminate()
	stopStartup := context.AfterFunc(parent, terminate)
	defer stopStartup()
	alloc, free := c.NewExecAllocator(life, flags...)
	defer free()
	browserCtx, cancel := c.NewContext(alloc)
	defer cancel()
	width, height := 960, 600
	var emu []c.EmulateViewportOption
	if opts.Mobile {
		width, height = 390, 844
		emu = []c.EmulateViewportOption{c.EmulateMobile, c.EmulatePortrait}
	}
	if err := c.Do(browserCtx, c.EmulateViewport(int64(width), int64(height), emu...)); err != nil {
		return result, fmt.Errorf("launch Chromium (try --browser): %w", err)
	}
	if !stopStartup() {
		return result, parent.Err()
	}
	defer func() {
		closeCtx, stop := context.WithTimeout(browserCtx, 2*time.Second)
		defer stop()
		_ = c.Cancel(closeCtx)
	}()
	ctx, stopWork := context.WithCancel(browserCtx)
	defer stopWork()
	stopForward := context.AfterFunc(parent, stopWork)
	defer stopForward()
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
	rec := &recording{ready: make(chan struct{}), awaitingDocument: !interactive}
	if opts.LocalOnly {
		if err := rec.guardDocuments(ctx); err != nil {
			return result, err
		}
	}
	if err := rec.listen(ctx); err != nil {
		return result, err
	}
	defer rec.drain()
	if !interactive {
		if err := rec.start(ctx); err != nil {
			return result, err
		}
	}
	response, err := c.Run(ctx, c.NavigateResponse(rawURL))
	rec.mu.Lock()
	guardErr := rec.err
	rec.mu.Unlock()
	if guardErr != nil {
		return result, guardErr
	}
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
	rec.drain()
	if _, err = c.Call(ctx, page.StopScreencast, cdp.Empty{}); err != nil {
		return result, err
	}
	type sample struct {
		FirstPaint float64     `json:"firstPaint"`
		Epoch      float64     `json:"epoch"`
		Started    bool        `json:"started"`
		Supported  bool        `json:"supported"`
		Trace      model.Trace `json:"trace"`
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
	// A frame queued before navigation may be delivered after FrameNavigated.
	// Filter on the compositor timestamp too. Interactions keep the last
	// pre-trigger image as the starting state instead.
	earliest := -1
	if !interactive {
		earliest = max(0, int(math.Floor(data.FirstPaint))-1)
	}
	frames, err := rec.finish(data.Epoch, data.Trace.Duration, earliest)
	if err != nil {
		return result, err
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
