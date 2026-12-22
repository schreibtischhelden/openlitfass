package httpfetch

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"openlitfass/backend/internal/logging"
)

// BlockRateLimit is the BlockedError.Reason for a source stopped by a
// server asking openLitfass to slow down: 429 Too Many Requests, or 503
// Service Unavailable with Retry-After. Unlike an opt-out, the condition is
// temporary, so app.Fetch keeps the source's events from the previous run.
const BlockRateLimit = "rate-limit"

const (
	// maxCrawlDelay caps a robots.txt Crawl-delay: larger values are
	// honoured as this, with a log line, so a typo like "Crawl-delay: 3600"
	// can't stall a whole run.
	maxCrawlDelay = 60 * time.Second
	// maxRetryAfter caps how long a Retry-After keeps a host blocked.
	maxRetryAfter = 24 * time.Hour
)

// hostThrottle keeps the per-host state of politeTransport: one request at
// a time, a minimum interval between request starts (robots.txt
// Crawl-delay) and rate limits from 429/503 responses. Hosts are compared
// by host and explicit port (URL.Host), so http:// and https:// of one
// site share the state.
type hostThrottle struct {
	now   func() time.Time
	sleep func(context.Context, time.Duration) error

	mu    sync.Mutex
	hosts map[string]*hostState
}

type hostState struct {
	// slot has room for one request: it is taken before the request and
	// given back when its response body is closed.
	slot      chan struct{}
	lastStart time.Time
	limited   *BlockedError // set by a 429/503 response, see startRun
	until     time.Time     // Retry-After of limited
}

func newHostThrottle() *hostThrottle {
	return &hostThrottle{now: time.Now, sleep: Sleep, hosts: map[string]*hostState{}}
}

// Sleep waits for d, or returns the error of ctx if it ends first.
func Sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (h *hostThrottle) state(host string) *hostState {
	h.mu.Lock()
	defer h.mu.Unlock()
	st, ok := h.hosts[host]
	if !ok {
		st = &hostState{slot: make(chan struct{}, 1)}
		h.hosts[host] = st
	}
	return st
}

// startRun begins a fetch run: rate limits whose Retry-After has passed
// are lifted. Within a run a limit stays, however short its Retry-After,
// so a rate-limited host is not asked again in the same run.
func (h *hostThrottle) startRun() {
	now := h.now()
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, st := range h.hosts {
		if st.limited != nil && !now.Before(st.until) {
			st.limited = nil
		}
	}
}

// acquire waits until no other request to host is in flight. The returned
// release may be called more than once.
func (h *hostThrottle) acquire(ctx context.Context, host string) (release func(), err error) {
	st := h.state(host)
	select {
	case st.slot <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	var once sync.Once
	return func() { once.Do(func() { <-st.slot }) }, nil
}

// limitedError returns the rate limit on host for u, or nil.
func (h *hostThrottle) limitedError(host string, u *url.URL) error {
	st := h.state(host)
	h.mu.Lock()
	defer h.mu.Unlock()
	if st.limited == nil {
		return nil
	}
	return &BlockedError{Reason: BlockRateLimit, URL: u.String(), Detail: st.limited.Detail}
}

// readyAt is the earliest start of the next request to host when requests
// must be interval apart.
func (h *hostThrottle) readyAt(host string, interval time.Duration) time.Time {
	st := h.state(host)
	h.mu.Lock()
	defer h.mu.Unlock()
	if st.lastStart.IsZero() || interval <= 0 {
		return time.Time{}
	}
	return st.lastStart.Add(interval)
}

// wait delays the caller, who holds host's slot, until interval has passed
// since the last request start, and records the new start. It fails at
// once if ctx would end before then: waiting would only burn the source's
// time limit.
func (h *hostThrottle) wait(ctx context.Context, host string, interval time.Duration) error {
	if d := h.readyAt(host, interval).Sub(h.now()); d > 0 {
		if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < d {
			return fmt.Errorf("next request to %s allowed in %s (robots.txt Crawl-delay), after the source's time limit - raise timeoutSeconds", host, d.Round(time.Second))
		}
		if err := h.sleep(ctx, d); err != nil {
			return err
		}
	}
	st := h.state(host)
	h.mu.Lock()
	st.lastStart = h.now()
	h.mu.Unlock()
	return nil
}

// checkResponse turns a rate-limit response into a *BlockedError and
// blocks host until its Retry-After (at least for the rest of the run).
// Other responses return nil.
func (h *hostThrottle) checkResponse(host string, u *url.URL, resp *http.Response, l *slog.Logger) error {
	now := h.now()
	wait, hasRetryAfter := parseRetryAfter(resp.Header.Get("Retry-After"), now)
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
	case resp.StatusCode == http.StatusServiceUnavailable && hasRetryAfter:
	default:
		return nil
	}
	if wait > maxRetryAfter {
		l.Info("Retry-After capped", logging.Text("host", host), slog.Duration("retry_after", wait), slog.Duration("cap", maxRetryAfter))
		wait = maxRetryAfter
	}
	detail := fmt.Sprintf("%s answered %s, no further requests to it this run", host, resp.Status)
	if hasRetryAfter {
		detail = fmt.Sprintf("%s answered %s with Retry-After %s, no further requests to it until %s",
			host, resp.Status, wait.Round(time.Second), now.Add(wait).UTC().Format(time.RFC3339))
	}
	blocked := &BlockedError{Reason: BlockRateLimit, URL: u.String(), Detail: detail}
	st := h.state(host)
	h.mu.Lock()
	st.limited, st.until = blocked, now.Add(wait)
	h.mu.Unlock()
	return blocked
}

// parseRetryAfter reads a Retry-After header: delay-seconds or an
// HTTP-date (RFC 9110 section 10.2.3). A time in the past means 0.
func parseRetryAfter(v string, now time.Time) (time.Duration, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, false
	}
	if n, err := strconv.ParseInt(v, 10, 64); err == nil {
		switch {
		case n <= 0:
			return 0, true
		case n > int64(maxRetryAfter/time.Second):
			return maxRetryAfter + time.Second, true // capped by the caller, with a log line
		}
		return time.Duration(n) * time.Second, true
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(t.Sub(now), 0), true
	}
	return 0, false
}

// capCrawlDelay limits a robots.txt Crawl-delay to maxCrawlDelay.
func capCrawlDelay(l *slog.Logger, origin string, d time.Duration) time.Duration {
	switch {
	case d <= 0:
		return 0
	case d > maxCrawlDelay:
		l.Info("robots.txt Crawl-delay capped", logging.Text("origin", origin), slog.Duration("crawl_delay", d), slog.Duration("cap", maxCrawlDelay))
		return maxCrawlDelay
	}
	return d
}

// releaseOnClose gives the host's slot back when the response body is
// closed, so the request counts as in flight until it has been read.
type releaseOnClose struct {
	io.ReadCloser
	release func()
}

func (b *releaseOnClose) Close() error {
	err := b.ReadCloser.Close()
	b.release()
	return err
}
