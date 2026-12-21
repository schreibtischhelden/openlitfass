// Package httpfetch is the HTTP transport every event source fetches
// through: one shared client that sends the openLitfass User-Agent,
// honours robots.txt and the other publisher opt-outs, throttles per host,
// refuses addresses that are not public, keeps redirects on the host and
// revalidates against an on-disk cache. It knows nothing about source
// types; package sources builds them on top of it and passes per-source
// options through the request context (context.go).
package httpfetch

import (
	"context"
	"net/http"
	"time"
)

// polite is the transport of httpClient; StartRun and ReadyAt use its
// per-host state too. Its connections go through guardedTransport
// (dialguard.go), robots.txt and tdmrep.json requests included.
var polite = withHTTPCache(newPoliteTransport(guardedTransport()))

// httpClient makes every request of every source, so all of them send
// the same User-Agent, honour robots.txt and the other opt-outs
// (optout.go) and are throttled per host - including each redirect hop,
// which http.Client passes through the transport too. Redirects stay on
// the host of the request (redirect.go). Below those checks sits the HTTP
// cache (httpcache.go), so a revalidated response (304) also counts as a
// request to the host.
var httpClient = &http.Client{Transport: polite, CheckRedirect: checkRedirect}

// Client returns the shared client of all source requests. Callers must
// not change it.
func Client() *http.Client { return httpClient }

// StartRun marks the start of a fetch run: hosts that rate-limited an
// earlier run are asked again once their Retry-After has passed.
// A robots.txt that still cannot be read is logged again.
func StartRun() {
	polite.throttle.startRun()
	polite.robots.startRun()
}

// ReadyAt is the earliest time a request to rawURL may start under the
// host's robots.txt Crawl-delay, as far as robots.txt is already known.
// A zero time means now. Sources that pace their own requests use it to
// wait outside the host's slot.
func ReadyAt(ctx context.Context, rawURL string) time.Time {
	return polite.readyAt(ctx, rawURL)
}
