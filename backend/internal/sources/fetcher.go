package sources

import (
	"context"
	"net/http"

	"openlitfass/backend/internal/model"
)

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
