// Package httpfetch is the HTTP transport every event source fetches
// through: a Client that sends the openLitfass User-Agent, honours
// robots.txt and the other publisher opt-outs, throttles per host, refuses
// addresses that are not public, keeps redirects on the host and
// revalidates against an on-disk cache. It knows nothing about source
// types; package sources builds them on top of it and passes per-source
// options through the request context (context.go).
//
// The package has no mutable package-level state: everything a fetch run
// needs lives in its Client, so independent Clients (and the tests that
// build them) do not affect each other.
package httpfetch

import (
	"context"
	"log/slog"
	"net/http"
	"time"
)

// Client makes every request of every source of a fetch run, so all of
// them send the same User-Agent, honour robots.txt and the other opt-outs
// (optout.go) and are throttled per host - including each redirect hop,
// which http.Client passes through the transport too. Redirects stay on
// the host of the request (redirect.go). Below those checks sits the HTTP
// cache (httpcache.go), so a revalidated response (304) also counts as a
// request to the host.
//
// A Client is safe for concurrent use. Its per-host state (throttle, rate
// limits, robots.txt and tdmrep.json) lives as long as the Client: the
// caller keeps one for as long as it fetches (serve across all its runs,
// fetch for its one run) and derives the Client of each run with ForRun,
// which sets the options of that run and shares the per-host state.
type Client struct {
	http   *http.Client
	polite *politeTransport
}

// Option configures a Client built by New or ForRun.
type Option func(*clientConfig)

type clientConfig struct {
	version, contact string
	allowPrivate     bool
	cache            *HTTPCache
	transport        http.RoundTripper
	log              *slog.Logger
}

// WithUserAgent sets the User-Agent of every request:
// "openLitfass/<version> (+https://openlitfass.org; +<contact>)". contact
// is the instance's own URL (instance.json userAgentContact, else baseUrl)
// and is left out when empty. Without it the version is "dev".
func WithUserAgent(version, contact string) Option {
	return func(c *clientConfig) { c.version, c.contact = version, contact }
}

// WithPrivateAddresses lets requests reach loopback, private and
// link-local addresses (instance.json allowPrivateAddresses,
// OL_ALLOW_PRIVATE_ADDRESSES) - for sources inside the operator's own
// network. Off by default (dialguard.go).
func WithPrivateAddresses(allow bool) Option {
	return func(c *clientConfig) { c.allowPrivate = allow }
}

// WithHTTPCache makes the requests use c (httpcache.go); without it, or
// with nil, nothing is cached.
func WithHTTPCache(c *HTTPCache) Option {
	return func(cfg *clientConfig) { cfg.cache = c }
}

// WithTransport sends the requests, robots.txt and tdmrep.json included,
// through rt instead of the default transport, below the checks and the
// HTTP cache. The default refuses addresses that are not public unless
// WithPrivateAddresses allows them; with rt that is up to rt.
func WithTransport(rt http.RoundTripper) Option {
	return func(c *clientConfig) { c.transport = rt }
}

// WithLogger makes the Client log to l: robots.txt that cannot be read,
// capped Crawl-delay and Retry-After. Without it the Client logs nothing.
func WithLogger(l *slog.Logger) Option {
	return func(c *clientConfig) { c.log = l }
}

// New returns a Client with fresh per-host state.
func New(opts ...Option) *Client {
	return newClient(nil, opts)
}

// ForRun starts a fetch run: it returns a Client configured by opts alone
// (c's own options do not carry over) that shares c's per-host state.
// Hosts that rate-limited an earlier run are asked again only once their
// Retry-After has passed, robots.txt and tdmrep.json are read again only
// when their cache entry expires, and a robots.txt that still cannot be
// read is logged again. c stays usable for later runs.
func (c *Client) ForRun(opts ...Option) *Client {
	c.polite.startRun()
	return newClient(c.polite.hostCaches, opts)
}

func newClient(hosts *hostCaches, opts []Option) *Client {
	var cfg clientConfig
	for _, opt := range opts {
		opt(&cfg)
	}
	base := cfg.transport
	if base == nil {
		base = guardedTransport(cfg.allowPrivate, isPublicAddrPort)
	}
	polite := newPoliteTransportWith(base, buildUserAgent(cfg.version, cfg.contact), hosts, cfg.log)
	withHTTPCache(polite, cfg.cache)
	return &Client{
		http:   &http.Client{Transport: polite, CheckRedirect: checkRedirect},
		polite: polite,
	}
}

// Do sends req like http.Client.Do, through every check of the Client.
func (c *Client) Do(req *http.Request) (*http.Response, error) {
	return c.http.Do(req)
}

// HTTPClient returns the *http.Client behind c, for code that takes one.
// Callers must not change it.
func (c *Client) HTTPClient() *http.Client { return c.http }

// UserAgent is the User-Agent header c sends.
func (c *Client) UserAgent() string { return c.polite.userAgent }

// ReadyAt is the earliest time a request to rawURL may start under the
// host's robots.txt Crawl-delay, as far as robots.txt is already known.
// A zero time means now. Sources that pace their own requests use it to
// wait outside the host's slot.
func (c *Client) ReadyAt(ctx context.Context, rawURL string) time.Time {
	return c.polite.readyAt(ctx, rawURL)
}
