package server

import (
	"log/slog"
	"net/http"
	"time"

	"openlitfass/backend/internal/settings"
)

// serverLimits bound how long one connection of the site's listener may
// take for each part of an exchange. Together with the connection cap
// (connLimiter) they make sure a slot is free again after a bounded time
// even if its client never goes away: without them 256 connections that
// do not read their response, or that drip a request body in, lock every
// visitor out for as long as they like.
type serverLimits struct {
	// header is the time for the request line and headers, counted from
	// the first byte expected (http.Server.ReadHeaderTimeout).
	header time.Duration
	// body is the time for a request body. The site takes no uploads, so
	// this only ends requests that announce a body and do not deliver it.
	body time.Duration
	// idle is how long a keep-alive connection may wait for its next
	// request. It is above the pool timeouts of the usual reverse proxies
	// (60 to 120 s), so the proxy closes first and does not send a request
	// into a connection that is being closed.
	idle time.Duration
	// stall is the time one write to the client may take (the file server
	// writes 32 KiB at a time). A client that stops reading is cut off
	// this long after the socket buffers are full.
	stall time.Duration
	// crowdedStall replaces stall while the listener is crowded (see
	// connLimiter), so that slots held by clients that do not read are free
	// again sooner while others wait for one.
	crowdedStall time.Duration
	// grace and minRate set the pace of a whole response: after grace, it
	// must have averaged minRate bytes per second. That bounds what a
	// client can hold a slot for by reading just fast enough not to stall.
	grace   time.Duration
	minRate int64
	// headerBytes caps the request line and headers
	// (http.Server.MaxHeaderBytes).
	headerBytes int
}

// defaultServerLimits apply unless the instance sets others (see
// settings.ServeLimits). A fixed http.Server.WriteTimeout would be wrong for
// the site, see the defaults in the settings package.
var defaultServerLimits = serverLimits{
	header:       settings.DefaultHeaderTimeout,
	body:         settings.DefaultBodyTimeout,
	idle:         settings.DefaultIdleTimeout,
	stall:        settings.DefaultStallTimeout,
	crowdedStall: settings.DefaultCrowdedStallTimeout,
	grace:        settings.DefaultMinRateGrace,
	minRate:      settings.DefaultMinRate,
	headerBytes:  settings.DefaultMaxHeaderBytes,
}

// limitsFrom converts the resolved settings.
func limitsFrom(l settings.ServeLimits) serverLimits {
	return serverLimits{
		header: l.HeaderTimeout, body: l.BodyTimeout, idle: l.IdleTimeout,
		stall: l.StallTimeout, crowdedStall: l.CrowdedStallTimeout,
		grace: l.MinRateGrace, minRate: l.MinRate, headerBytes: l.MaxHeaderBytes,
	}
}

// server returns an http.Server for the site with the limits applied to h.
// crowded, if not nil, reports whether crowdedStall applies.
func (l serverLimits) server(h http.Handler, crowded func() bool) *http.Server {
	return &http.Server{
		Handler:           l.handler(h, crowded),
		ReadHeaderTimeout: l.header,
		IdleTimeout:       l.idle,
		MaxHeaderBytes:    l.headerBytes,
	}
}

// handler wraps h with the deadlines for the request body and the
// response. http.Server.ReadTimeout is not used for the body: its deadline
// stays in force while the handler runs and would cancel the context of a
// download that takes longer.
func (l serverLimits) handler(h http.Handler, crowded func() bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rc := http.NewResponseController(w)
		if r.ContentLength != 0 {
			// The server reads what is left of the body after the handler,
			// under this deadline.
			_ = rc.SetReadDeadline(time.Now().Add(l.body))
		}
		pw := &pacedWriter{ResponseWriter: w, rc: rc, limits: l, crowded: crowded, start: time.Now()}
		pw.extendDeadline()
		// The server flushes the end of the response after the handler.
		defer pw.extendDeadline()
		h.ServeHTTP(pw, r)
	})
}

// pacedWriter moves the connection's write deadline with every write, so
// that a response may take as long as it needs while the client keeps
// reading at a usable pace.
type pacedWriter struct {
	http.ResponseWriter
	rc      *http.ResponseController
	limits  serverLimits
	crowded func() bool
	start   time.Time
	sent    int64
}

func (w *pacedWriter) Write(p []byte) (int, error) {
	w.sent += int64(len(p))
	w.extendDeadline()
	return w.ResponseWriter.Write(p)
}

func (w *pacedWriter) extendDeadline() {
	stall := w.limits.stall
	if w.crowded != nil && w.limits.crowdedStall > 0 && w.crowded() {
		stall = min(stall, w.limits.crowdedStall)
	}
	deadline := time.Now().Add(stall)
	earned := time.Duration(float64(w.sent) / float64(w.limits.minRate) * float64(time.Second))
	if paced := w.start.Add(w.limits.grace + earned); paced.Before(deadline) {
		deadline = paced
	}
	// Not every ResponseWriter has deadlines (tests call handlers directly).
	_ = w.rc.SetWriteDeadline(deadline)
}

// internalServer returns an http.Server for the listeners that are not
// public (metrics, health): small answers to local clients, so plain
// timeouts for the whole request and the whole response do. Their error log
// names client addresses as logIP (settings.LogClientIP*) says.
func internalServer(addr string, h http.Handler, l *slog.Logger, logIP string) *http.Server {
	return &http.Server{
		ErrorLog:          serverErrorLog(l, logIP),
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: defaultServerLimits.header,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       defaultServerLimits.idle,
		MaxHeaderBytes:    defaultServerLimits.headerBytes,
	}
}
