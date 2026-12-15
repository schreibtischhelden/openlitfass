package sources

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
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
	// robotsErrorTTL is how long a robots.txt that could not be read (5xx,
	// no answer, unreadable or unparsable) counts as "no restrictions"
	// before it is tried again: short, so a file that comes back is read
	// soon, yet the requests of one run don't each retry a failing server.
	robotsErrorTTL = 15 * time.Minute
	// robotsFetchTimeout bounds the robots.txt request itself.
	robotsFetchTimeout = 15 * time.Second
	// robotsMaxRedirects follows RFC 9309 ("at least five"); other than
	// the RFC allows, a redirect to another host is not followed.
	robotsMaxRedirects = 5
)

// BlockRobots is the BlockedError.Reason for a request robots.txt forbids.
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
// which http.Client passes through the transport too. Redirects stay on
// the host of the request (redirect.go). Below those checks sits the HTTP
// cache (httpcache.go), so a revalidated response (304) also counts as a
// request to the host.
var httpClient = &http.Client{Transport: polite, CheckRedirect: checkRedirect}

// StartRun marks the start of a fetch run: hosts that rate-limited an
// earlier run are asked again once their Retry-After has passed.
// A robots.txt that still cannot be read is logged again. Hosts that
// timed out in an earlier run are tried again (withHostTimeouts).
func StartRun() {
	timedOutHosts.reset()
	polite.throttle.startRun()
	polite.robots.startRun()
}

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
	if c := credentialsFrom(req.Context()); c != nil && c.sendsTo(req.URL) {
		req.Header.Set("Authorization", c.authorization)
	}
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
	logged  map[string]bool // origins whose unread robots.txt this run has logged
}

type robotsEntry struct {
	data       *robotstxt.RobotsData
	unread     string        // why robots.txt could not be read; data then allows everything
	crawlDelay time.Duration // Crawl-delay for openLitfass, capped
	expires    time.Time
}

func newRobotsCache(base http.RoundTripper) *robotsCache {
	return &robotsCache{
		client: &http.Client{
			Transport: userAgentTransport{base},
			// A redirect off the host is not followed either (redirect.go);
			// the 3xx answer then counts as "no file".
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= robotsMaxRedirects || checkFollowUp("redirect", via[0].URL, via[len(via)-1].URL, req.URL) != nil {
					return http.ErrUseLastResponse
				}
				return nil
			},
		},
		now:     time.Now,
		origins: map[string]robotsEntry{},
		logged:  map[string]bool{},
	}
}

// startRun begins a fetch run: an origin whose robots.txt cannot be read
// is logged once per run.
func (c *robotsCache) startRun() {
	c.mu.Lock()
	c.logged = map[string]bool{}
	c.mu.Unlock()
}

// logEscaper escapes what could forge or hide a log line: the C0 control
// characters, DEL, the C1 control characters (U+0085 NEL among them) and
// the Unicode line and paragraph separators. The pairs are literals so
// that CodeQL's go/log-injection query recognises the replacer as a
// sanitizer.
var logEscaper = strings.NewReplacer(
	"\x00", `\x00`, "\x01", `\x01`, "\x02", `\x02`, "\x03", `\x03`,
	"\x04", `\x04`, "\x05", `\x05`, "\x06", `\x06`, "\x07", `\x07`,
	"\x08", `\x08`, "\t", `\t`, "\n", `\n`, "\x0b", `\x0b`,
	"\x0c", `\x0c`, "\r", `\r`, "\x0e", `\x0e`, "\x0f", `\x0f`,
	"\x10", `\x10`, "\x11", `\x11`, "\x12", `\x12`, "\x13", `\x13`,
	"\x14", `\x14`, "\x15", `\x15`, "\x16", `\x16`, "\x17", `\x17`,
	"\x18", `\x18`, "\x19", `\x19`, "\x1a", `\x1a`, "\x1b", `\x1b`,
	"\x1c", `\x1c`, "\x1d", `\x1d`, "\x1e", `\x1e`, "\x1f", `\x1f`,
	"\x7f", `\x7f`, "\u0080", `\u0080`, "\u0081", `\u0081`, "\u0082", `\u0082`,
	"\u0083", `\u0083`, "\u0084", `\u0084`, "\u0085", `\u0085`, "\u0086", `\u0086`,
	"\u0087", `\u0087`, "\u0088", `\u0088`, "\u0089", `\u0089`, "\u008a", `\u008a`,
	"\u008b", `\u008b`, "\u008c", `\u008c`, "\u008d", `\u008d`, "\u008e", `\u008e`,
	"\u008f", `\u008f`, "\u0090", `\u0090`, "\u0091", `\u0091`, "\u0092", `\u0092`,
	"\u0093", `\u0093`, "\u0094", `\u0094`, "\u0095", `\u0095`, "\u0096", `\u0096`,
	"\u0097", `\u0097`, "\u0098", `\u0098`, "\u0099", `\u0099`, "\u009a", `\u009a`,
	"\u009b", `\u009b`, "\u009c", `\u009c`, "\u009d", `\u009d`, "\u009e", `\u009e`,
	"\u009f", `\u009f`, "\u2028", `\u2028`, "\u2029", `\u2029`,
)

// LogSafe returns s with control characters and line separators escaped
// (`\n`, `\x1b`, `\u2028`), for text from remote servers on its way into
// the log: status lines, Go errors that quote a certificate or a URL.
// Everything else, invalid UTF-8 included, is left as it is.
func LogSafe(s string) string { return logEscaper.Replace(s) }

func (c *robotsCache) logUnread(origin, reason string) {
	c.mu.Lock()
	seen := c.logged[origin]
	c.logged[origin] = true
	c.mu.Unlock()
	if !seen {
		log.Printf("%s/robots.txt %s, no restrictions applied", LogSafe(origin), LogSafe(reason)) //nolint:gosec // G706: both pass LogSafe, which escapes control characters and line separators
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
	if entry.unread != "" {
		c.logUnread(origin, entry.unread)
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

// fetch loads origin/robots.txt: 2xx is parsed, 4xx (and an unresolved
// redirect) means no restrictions, as in RFC 9309 section 2.3.1. 5xx, no
// answer and a file that cannot be read or parsed mean no restrictions
// too, for robotsErrorTTL only. That departs from RFC 9309 section
// 2.3.1.4 ("unreachable" means complete disallow) on purpose: only a file
// that was read can disallow, else a short outage of robots.txt would
// take the publisher's events off the calendar (a blocked source keeps
// none, see app.Fetch). An error is returned only when the source's own
// context ended or the address is not public (dialguard.go) - that says
// nothing about the site and is not cached.
func (c *robotsCache) fetch(ctx context.Context, origin string) (robotsEntry, error) {
	now := c.now()
	allowAll := func() *robotstxt.RobotsData {
		data, _ := robotstxt.FromStatusAndBytes(http.StatusNotFound, nil)
		return data
	}
	unread := func(reason string) (robotsEntry, error) {
		return robotsEntry{data: allowAll(), unread: reason, expires: now.Add(robotsErrorTTL)}, nil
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
		return unread(fmt.Sprintf("unreachable (%v)", err))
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
			return unread(fmt.Sprintf("could not be read (%v)", err))
		}
		data, err := robotstxt.FromBytes(body)
		if err != nil {
			return unread(fmt.Sprintf("could not be parsed (%v)", err))
		}
		var delay time.Duration
		if g := data.FindGroup(productToken); g != nil {
			delay = capCrawlDelay(origin, g.CrawlDelay)
		}
		return robotsEntry{data: data, crawlDelay: delay, expires: now.Add(robotsTTL)}, nil
	case status >= 300 && status < 500:
		return robotsEntry{data: allowAll(), expires: now.Add(robotsTTL)}, nil
	default:
		return unread("answered " + resp.Status)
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
