package capture

import (
	"context"
	"errors"
	"net/netip"
	"net/url"
	"strings"

	"github.com/chromedp/cdproto/fetch"
	"github.com/chromedp/cdproto/network"
	c "github.com/chromedp/chromedp"
)

var errLocalDocument = errors.New("--local-only requires a loopback HTTP(S) document, including on redirects")

func localDocument(u *url.URL) bool {
	if u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	host := u.Hostname()
	if strings.EqualFold(host, "localhost") {
		return true
	}
	addr, err := netip.ParseAddr(host)
	return err == nil && addr.Zone() == "" && addr.IsLoopback()
}

// Intercept document requests before dispatch, including redirect hops. This
// option deliberately leaves subresource loading to the app. It is not a sandbox.
func (r *recording) guardDocuments(ctx context.Context) error {
	if err := c.Listen(ctx, func(event any) {
		paused, ok := event.(*fetch.EventRequestPaused)
		if !ok {
			return
		}
		u, err := url.Parse(paused.Request.URL)
		allowed := err == nil && localDocument(u)
		if !allowed {
			r.fail(errLocalDocument)
		}
		go func() {
			if !allowed {
				_, _ = c.Call(ctx, fetch.FailRequest, fetch.FailRequestParams{RequestID: paused.RequestID, ErrorReason: network.ErrorReasonBlockedByClient})
				return
			}
			if _, err := c.Call(ctx, fetch.ContinueRequest, fetch.ContinueRequestParams{RequestID: paused.RequestID}); err != nil && ctx.Err() == nil {
				r.fail(err)
			}
		}()
	}); err != nil {
		return err
	}
	_, err := c.Call(ctx, fetch.Enable, fetch.EnableParams{Patterns: []*fetch.RequestPattern{{ResourceType: network.ResourceTypeDocument}}})
	return err
}
