package httpfetch

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"openlitfass/backend/internal/logging"
)

// politeTransport sets the User-Agent, checks robots.txt and tdmrep.json
// and throttles per host (throttle.go) before handing a request to base,
// and checks the opt-outs of the response after (optout.go).
type politeTransport struct {
	base      http.RoundTripper
	userAgent string
	// meta fetches robots.txt and tdmrep.json: with the User-Agent, but
	// without the checks and the HTTP cache.
	meta *http.Client
	// cache is the HTTP cache below the checks (withHTTPCache), or nil.
	cache *HTTPCache
	// log receives what the checks log; never nil.
	log *slog.Logger
	*hostCaches
}

// hostCaches is the per-host state of politeTransport, which a Client
// shares with the Clients of its runs (Client.ForRun).
type hostCaches struct {
	robots   *robotsCache
	tdmrep   *tdmrepCache
	throttle *hostThrottle
}

func newHostCaches() *hostCaches {
	return &hostCaches{robots: newRobotsCache(), tdmrep: newTDMRepCache(), throttle: newHostThrottle()}
}

// startRun begins a fetch run: hosts that rate-limited an earlier run are
// asked again once their Retry-After has passed, and a robots.txt that
// still cannot be read is logged again.
func (h *hostCaches) startRun() {
	h.throttle.startRun()
	h.robots.startRun()
}

// newPoliteTransport is a politeTransport with the default User-Agent and
// fresh per-host state.
func newPoliteTransport(base http.RoundTripper) *politeTransport {
	return newPoliteTransportWith(base, buildUserAgent("", ""), nil, nil)
}

// newPoliteTransportWith sends through base as userAgent and logs to l;
// hosts nil means fresh per-host state, l nil no log.
func newPoliteTransportWith(base http.RoundTripper, userAgent string, hosts *hostCaches, l *slog.Logger) *politeTransport {
	if hosts == nil {
		hosts = newHostCaches()
	}
	return &politeTransport{base: base, userAgent: userAgent, meta: newMetaClient(base, userAgent), hostCaches: hosts, log: logging.OrDiscard(l)}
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
		if interval, err = t.robots.check(ctx, t.meta, req.URL, t.log); err != nil {
			release()
			return nil, closeRequestBody(req, err)
		}
	}
	fileTDM := tdmUnset
	if !tdmIgnored(ctx) {
		if fileTDM, err = t.tdmrep.reservation(ctx, t.meta, req.URL); err != nil {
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
	if err := t.throttle.checkResponse(host, req.URL, resp, t.log); err != nil {
		_ = resp.Body.Close()
		release()
		return nil, err
	}
	if resp, err = checkResponse(resp, fileTDM); err != nil {
		forgetCached(t.cache, req)
		release()
		return nil, err
	}
	resp.Body = &releaseOnClose{ReadCloser: resp.Body, release: release}
	return resp, nil
}

func (t *politeTransport) send(req *http.Request) (*http.Response, error) {
	// A RoundTripper must not modify the caller's request.
	req = req.Clone(req.Context())
	req.Header.Set("User-Agent", t.userAgent)
	if c := CredentialsFrom(req.Context()); c != nil && c.sendsTo(req.URL) {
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

// userAgentTransport only sets the User-Agent (for robots.txt itself,
// which must not go through the robots.txt check).
type userAgentTransport struct {
	base      http.RoundTripper
	userAgent string
}

func (t userAgentTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("User-Agent", t.userAgent)
	return t.base.RoundTrip(req)
}
