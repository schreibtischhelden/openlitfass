package httpfetch

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/temoto/robotstxt"

	"openlitfass/backend/internal/logging"
)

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

// robotsCache keeps one parsed robots.txt per origin (scheme://host:port).
type robotsCache struct {
	now func() time.Time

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

func newRobotsCache() *robotsCache {
	return &robotsCache{
		now:     time.Now,
		origins: map[string]robotsEntry{},
		logged:  map[string]bool{},
	}
}

// newMetaClient is the client of robots.txt and tdmrep.json requests:
// they go to base with the User-Agent, but must not go through the
// robots.txt check themselves.
func newMetaClient(base http.RoundTripper, userAgent string) *http.Client {
	return &http.Client{
		Transport: userAgentTransport{base: base, userAgent: userAgent},
		// A redirect off the host is not followed either (redirect.go);
		// the 3xx answer then counts as "no file".
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= robotsMaxRedirects || checkFollowUp("redirect", via[0].URL, via[len(via)-1].URL, req.URL) != nil {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
}

// startRun begins a fetch run: an origin whose robots.txt cannot be read
// is logged once per run.
func (c *robotsCache) startRun() {
	c.mu.Lock()
	c.logged = map[string]bool{}
	c.mu.Unlock()
}

func (c *robotsCache) logUnread(l *slog.Logger, origin, reason string) {
	c.mu.Lock()
	seen := c.logged[origin]
	c.logged[origin] = true
	c.mu.Unlock()
	if !seen {
		l.Warn("robots.txt not usable, no restrictions applied", logging.Text("origin", origin), logging.Text("reason", reason))
	}
}

// check returns a *BlockedError if robots.txt forbids u for openLitfass,
// else the origin's Crawl-delay for openLitfass (0 if none). client
// fetches a robots.txt that is not cached; l receives what is logged.
func (c *robotsCache) check(ctx context.Context, client *http.Client, u *url.URL, l *slog.Logger) (time.Duration, error) {
	if u.Scheme != "http" && u.Scheme != "https" {
		return 0, nil
	}
	origin := u.Scheme + "://" + u.Host
	l = logging.OrDiscard(l)
	entry, err := c.get(ctx, client, origin, l)
	if err != nil {
		return 0, err
	}
	if entry.unread != "" {
		c.logUnread(l, origin, entry.unread)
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

func (c *robotsCache) get(ctx context.Context, client *http.Client, origin string, l *slog.Logger) (robotsEntry, error) {
	now := c.now()
	c.mu.Lock()
	entry, ok := c.origins[origin]
	c.mu.Unlock()
	if ok && now.Before(entry.expires) {
		return entry, nil
	}

	entry, err := c.fetch(ctx, client, origin, l)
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
func (c *robotsCache) fetch(ctx context.Context, client *http.Client, origin string, l *slog.Logger) (robotsEntry, error) {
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
	resp, err := client.Do(req) //nolint:gosec // see NewRequestWithContext above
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
			delay = capCrawlDelay(l, origin, g.CrawlDelay)
		}
		return robotsEntry{data: data, crawlDelay: delay, expires: now.Add(robotsTTL)}, nil
	case status >= 300 && status < 500:
		return robotsEntry{data: allowAll(), expires: now.Add(robotsTTL)}, nil
	default:
		return unread("answered " + resp.Status)
	}
}
