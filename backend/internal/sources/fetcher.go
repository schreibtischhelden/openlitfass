package sources

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/temoto/robotstxt"

	"openlitfass/backend/internal/model"
)

// productToken is the name openLitfass sends in its User-Agent and looks
// for in robots.txt groups (RFC 9309 matches it case-insensitively).
const productToken = "openLitfass"

// projectURL tells site operators where to find out who is fetching.
const projectURL = "https://openlitfass.org"

const (
	// robotsMaxBytes is the part of a robots.txt that is parsed; RFC 9309
	// requires at least 500 KiB.
	robotsMaxBytes = 500 << 10
	// robotsTTL is how long a fetched robots.txt is used (RFC 9309: at
	// most 24 hours).
	robotsTTL = 24 * time.Hour
	// robotsErrorTTL is how long an unreachable robots.txt (5xx, network
	// error) blocks its host before it is tried again, so the requests of
	// one run don't each retry a failing server.
	robotsErrorTTL = 15 * time.Minute
	// robotsFetchTimeout bounds the robots.txt request itself.
	robotsFetchTimeout = 15 * time.Second
	// robotsMaxRedirects follows RFC 9309 ("at least five").
	robotsMaxRedirects = 5
)

// BlockRobots is the BlockedError.Reason for a request robots.txt forbids
// (or that couldn't be checked because robots.txt was unreachable).
const BlockRobots = "robots"

// BlockedError means a publisher's signal stopped a request: an opt-out
// (the source's events are dropped for that run, without falling back to
// the previous run's events, see app.Fetch) or a rate limit
// (BlockRateLimit, temporary, so the previous events are kept).
type BlockedError struct {
	Reason string // e.g. BlockRobots
	URL    string // the request that was not made
	Detail string
}

func (e *BlockedError) Error() string {
	return fmt.Sprintf("blocked (%s): %s: %s", e.Reason, e.URL, e.Detail)
}

// BlockReason returns the BlockedError.Reason in err's chain, or "".
func BlockReason(err error) string {
	var b *BlockedError
	if errors.As(err, &b) {
		return b.Reason
	}
	return ""
}

var currentUserAgent atomic.Pointer[string]

// SetUserAgent sets the User-Agent of every source request:
// "openLitfass/<version> (+https://openlitfass.org; +<contact>)". contact
// is the instance's own URL (instance.json userAgentContact, else baseUrl)
// and is left out when empty.
func SetUserAgent(version, contact string) {
	ua := buildUserAgent(version, contact)
	currentUserAgent.Store(&ua)
}

// UserAgent is the User-Agent header sources send.
func UserAgent() string {
	if ua := currentUserAgent.Load(); ua != nil {
		return *ua
	}
	return buildUserAgent("", "")
}

// ProjectUserAgent is the User-Agent without the instance part, for
// requests to the openLitfass project itself (update check): the project
// has no need to learn which instance is asking.
func ProjectUserAgent(version string) string {
	return buildUserAgent(version, "")
}

func buildUserAgent(version, contact string) string {
	version = strings.TrimPrefix(strings.TrimSpace(version), "v")
	if version == "" {
		version = "dev"
	}
	comment := "+" + projectURL
	if c := sanitizeComment(contact); c != "" {
		comment += "; +" + c
	}
	return productToken + "/" + version + " (" + comment + ")"
}

// sanitizeComment keeps contact usable inside the header's comment: no
// control characters, no parentheses or separators that would end it.
func sanitizeComment(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == '(' || r == ')' || r == ';' {
			return -1
		}
		return r
	}, s))
}

type ignoreRobotsKey struct{}

// withRobotsIgnored marks ctx so requests made with it skip the robots.txt
// check (source config "ignoreRobots").
func withRobotsIgnored(ctx context.Context) context.Context {
	return context.WithValue(ctx, ignoreRobotsKey{}, true)
}

func robotsIgnored(ctx context.Context) bool {
	v, _ := ctx.Value(ignoreRobotsKey{}).(bool)
	return v
}

// withIgnoreRobots runs inner with the robots.txt check switched off.
func withIgnoreRobots(inner Source) Source {
	return &ignoreRobotsSource{inner: inner}
}

type ignoreRobotsSource struct {
	inner Source
}

func (s *ignoreRobotsSource) Name() string { return s.inner.Name() }

func (s *ignoreRobotsSource) Fetch(ctx context.Context) ([]model.Event, error) {
	return s.inner.Fetch(withRobotsIgnored(ctx))
}

// polite is the transport of httpClient; StartRun and the request pacing
// of step sources (pacer) use its per-host state too. Its connections go
// through guardedTransport (dialguard.go), robots.txt and tdmrep.json
// requests included.
var polite = withHTTPCache(newPoliteTransport(guardedTransport()))

// httpClient makes every request of every source, so all of them send
// the same User-Agent, honour robots.txt and the other opt-outs
// (optout.go) and are throttled per host - including each redirect hop,
// which http.Client passes through the transport too. Below those checks
// sits the HTTP cache (httpcache.go), so a revalidated response (304)
// also counts as a request to the host.
var httpClient = &http.Client{Transport: polite}

// StartRun marks the start of a fetch run: hosts that rate-limited an
// earlier run are asked again once their Retry-After has passed.
func StartRun() { polite.throttle.startRun() }

// politeTransport sets the User-Agent, checks robots.txt and tdmrep.json
// and throttles per host (throttle.go) before handing a request to base,
// and checks the opt-outs of the response after (optout.go).
type politeTransport struct {
	base     http.RoundTripper
	robots   *robotsCache
	tdmrep   *tdmrepCache
	throttle *hostThrottle
}

func newPoliteTransport(base http.RoundTripper) *politeTransport {
	robots := newRobotsCache(base)
	return &politeTransport{base: base, robots: robots, tdmrep: newTDMRepCache(robots.client), throttle: newHostThrottle()}
}

// RoundTrip lets one request per host run at a time: the host's slot is
// held from the robots.txt check until the response body is closed.
// Requests start at least the host's robots.txt Crawl-delay apart, and a
// host that answered 429 (or 503 with Retry-After) gets no further
// requests this run.
func (t *politeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
		return t.send(req)
	}
	ctx := req.Context()
	host := strings.ToLower(req.URL.Host)
	release, err := t.throttle.acquire(ctx, host)
	if err != nil {
		return nil, closeRequestBody(req, err)
	}
	if err := t.throttle.limitedError(host, req.URL); err != nil {
		release()
		return nil, closeRequestBody(req, err)
	}
	var interval time.Duration
	if !robotsIgnored(ctx) {
		if interval, err = t.robots.check(ctx, req.URL); err != nil {
			release()
			return nil, closeRequestBody(req, err)
		}
	}
	fileTDM := tdmUnset
	if !tdmIgnored(ctx) {
		if fileTDM, err = t.tdmrep.reservation(ctx, req.URL); err != nil {
			release()
			return nil, closeRequestBody(req, err)
		}
	}
	if err := t.throttle.wait(ctx, host, interval); err != nil {
		release()
		return nil, closeRequestBody(req, err)
	}
	resp, err := t.send(req)
	if err != nil {
		release()
		return nil, err
	}
	if err := t.throttle.checkResponse(host, req.URL, resp); err != nil {
		_ = resp.Body.Close()
		release()
		return nil, err
	}
	if resp, err = checkResponse(resp, fileTDM); err != nil {
		forgetCached(req)
		release()
		return nil, err
	}
	resp.Body = &releaseOnClose{ReadCloser: resp.Body, release: release}
	return resp, nil
}

func (t *politeTransport) send(req *http.Request) (*http.Response, error) {
	// A RoundTripper must not modify the caller's request.
	req = req.Clone(req.Context())
	req.Header.Set("User-Agent", UserAgent())
	return t.base.RoundTrip(req)
}

// readyAt is the earliest time a request to rawURL may start under the
// host's robots.txt Crawl-delay, as far as robots.txt is already known.
// A zero time means now.
func (t *politeTransport) readyAt(ctx context.Context, rawURL string) time.Time {
	u, err := url.Parse(rawURL)
	if err != nil || robotsIgnored(ctx) || (u.Scheme != "http" && u.Scheme != "https") {
		return time.Time{}
	}
	return t.throttle.readyAt(strings.ToLower(u.Host), t.robots.cachedCrawlDelay(u.Scheme+"://"+u.Host))
}

// closeRequestBody closes the body of a request that is not sent, as a
// RoundTripper must, and returns err.
func closeRequestBody(req *http.Request, err error) error {
	if req.Body != nil {
		_ = req.Body.Close()
	}
	return err
}

// robotsCache keeps one parsed robots.txt per origin (scheme://host:port).
type robotsCache struct {
	client *http.Client
	now    func() time.Time

	mu      sync.Mutex
	origins map[string]robotsEntry
}

type robotsEntry struct {
	data       *robotstxt.RobotsData // nil: unreachable, everything blocked
	detail     string                // why data is nil
	crawlDelay time.Duration         // Crawl-delay for openLitfass, capped
	expires    time.Time
}

func newRobotsCache(base http.RoundTripper) *robotsCache {
	return &robotsCache{
		client: &http.Client{
			Transport: userAgentTransport{base},
			CheckRedirect: func(_ *http.Request, via []*http.Request) error {
				if len(via) >= robotsMaxRedirects {
					return http.ErrUseLastResponse
				}
				return nil
			},
		},
		now:     time.Now,
		origins: map[string]robotsEntry{},
	}
}

// check returns a *BlockedError if robots.txt forbids u for openLitfass,
// else the origin's Crawl-delay for openLitfass (0 if none).
func (c *robotsCache) check(ctx context.Context, u *url.URL) (time.Duration, error) {
	if u.Scheme != "http" && u.Scheme != "https" {
		return 0, nil
	}
	origin := u.Scheme + "://" + u.Host
	entry, err := c.get(ctx, origin)
	if err != nil {
		return 0, err
	}
	if entry.data == nil {
		return 0, &BlockedError{Reason: BlockRobots, URL: u.String(), Detail: entry.detail}
	}
	path := u.RequestURI()
	if !entry.data.TestAgent(path, productToken) {
		return 0, &BlockedError{Reason: BlockRobots, URL: u.String(),
			Detail: fmt.Sprintf("%s/robots.txt disallows %s for %s", origin, path, productToken)}
	}
	return entry.crawlDelay, nil
}

// cachedCrawlDelay is origin's Crawl-delay if its robots.txt is cached,
// without fetching it.
func (c *robotsCache) cachedCrawlDelay(origin string) time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	if entry, ok := c.origins[origin]; ok && c.now().Before(entry.expires) {
		return entry.crawlDelay
	}
	return 0
}

func (c *robotsCache) get(ctx context.Context, origin string) (robotsEntry, error) {
	now := c.now()
	c.mu.Lock()
	entry, ok := c.origins[origin]
	c.mu.Unlock()
	if ok && now.Before(entry.expires) {
		return entry, nil
	}

	entry, err := c.fetch(ctx, origin)
	if err != nil {
		return entry, err
	}
	c.mu.Lock()
	c.origins[origin] = entry
	c.mu.Unlock()
	return entry, nil
}

// fetch loads origin/robots.txt and applies RFC 9309 section 2.3.1:
// 2xx is parsed, 4xx (and an unresolved redirect) means no restrictions,
// 5xx or no answer means everything is disallowed. An error is returned
// only when the source's own context ended or the address is not public
// (dialguard.go) - that says nothing about the site and is not cached.
func (c *robotsCache) fetch(ctx context.Context, origin string) (robotsEntry, error) {
	now := c.now()
	unreachable := func(detail string) (robotsEntry, error) {
		return robotsEntry{detail: detail, expires: now.Add(robotsErrorTTL)}, nil
	}

	rctx, cancel := context.WithTimeout(ctx, robotsFetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodGet, origin+"/robots.txt", nil) //nolint:gosec // origin is the host of a configured source URL, the request the source is about to make anyway
	if err != nil {
		return robotsEntry{}, fmt.Errorf("robots.txt for %s: %w", origin, err)
	}
	req.Header.Set("Accept", "text/plain, */*;q=0.5")
	resp, err := c.client.Do(req) //nolint:gosec // see NewRequestWithContext above
	if err != nil {
		if ctx.Err() != nil {
			return robotsEntry{}, fmt.Errorf("robots.txt for %s: %w", origin, ctx.Err())
		}
		// Not the site's answer either: the source fails, it is not opted out.
		if p := privateAddressError(err); p != nil {
			return robotsEntry{}, fmt.Errorf("%s: %w", origin, p)
		}
		return unreachable(fmt.Sprintf("%s/robots.txt unreachable (%v), treated as disallow-all", origin, err))
	}
	defer resp.Body.Close()

	status := resp.StatusCode
	switch {
	case status >= 200 && status < 300:
		body, err := io.ReadAll(io.LimitReader(resp.Body, robotsMaxBytes))
		if err != nil {
			if ctx.Err() != nil {
				return robotsEntry{}, fmt.Errorf("robots.txt for %s: %w", origin, ctx.Err())
			}
			return unreachable(fmt.Sprintf("%s/robots.txt could not be read (%v), treated as disallow-all", origin, err))
		}
		data, err := robotstxt.FromBytes(body)
		if err != nil {
			return unreachable(fmt.Sprintf("%s/robots.txt could not be parsed (%v), treated as disallow-all", origin, err))
		}
		var delay time.Duration
		if g := data.FindGroup(productToken); g != nil {
			delay = capCrawlDelay(origin, g.CrawlDelay)
		}
		return robotsEntry{data: data, crawlDelay: delay, expires: now.Add(robotsTTL)}, nil
	case status >= 300 && status < 500:
		data, _ := robotstxt.FromStatusAndBytes(http.StatusNotFound, nil)
		return robotsEntry{data: data, expires: now.Add(robotsTTL)}, nil
	default:
		return unreachable(fmt.Sprintf("%s/robots.txt answered %s, treated as disallow-all", origin, resp.Status))
	}
}

// userAgentTransport only sets the User-Agent (for robots.txt itself,
// which must not go through the robots.txt check).
type userAgentTransport struct {
	base http.RoundTripper
}

func (t userAgentTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("User-Agent", UserAgent())
	return t.base.RoundTrip(req)
}
