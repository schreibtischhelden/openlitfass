package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/update"
)

// shutdownTimeout bounds the shutdown of Run after the shutdown delay.
// Shorter than the 10 s grace period Docker gives a container before
// SIGKILL, so the process ends on its own terms.
const shutdownTimeout = 8 * time.Second

// removalBudget is how long removing old builds may go on once the site is
// closed; what is left then goes at a later start.
const removalBudget = shutdownTimeout / 4

// oldBuildGrace is how long the previous build stays on disk after a new
// one went live, for requests still being served from it.
const oldBuildGrace = 30 * time.Second

// errTasksRunning is what Run returns when a background task ignored the
// cancellation for the whole shutdownTimeout.
var errTasksRunning = errors.New("background tasks did not stop in time")

// lifetimeDone is closed when Run has closed the site's listener; never, if
// Run is not running.
func (s *Server) lifetimeDone() <-chan struct{} {
	if s.lifetime == nil {
		return nil
	}
	return s.lifetime.Done()
}

// listeners are the HTTP servers of one Run and what ends them.
type listeners struct {
	site *http.Server
	// health and metrics are the listeners of HealthAddr and MetricsAddr;
	// nil when not started. They close after the site, so a health check
	// gets its 503 until the process ends.
	health, metrics *http.Server
	// failed receives the error of a listener that stopped by itself.
	failed chan error
	serve  sync.WaitGroup
}

// Run serves on addr until ctx is cancelled. The listeners open first; until
// the first build is online, the site and /healthz answer 503 while /livez
// answers 200. It builds from existing data first (so the site is up within
// seconds), then fetches right away and every Interval.
//
// On shutdown, in this order:
//   - /healthz answers 503, /livez 200; a running build or fetch is
//     cancelled (see Rebuild and app.Fetch), and no new one starts;
//   - for ShutdownDelay the site still accepts and serves requests, unless
//     there is no build to serve yet;
//   - the site's listener closes and open requests finish;
//   - the health and metrics listeners close.
//
// Run waits for every goroutine it started and returns within ShutdownDelay
// plus shutdownTimeout. It returns nil after an interrupted build, and an
// error if open requests or background tasks did not end in time. A listener
// that fails ends Run without a delay.
func (s *Server) Run(ctx context.Context, addr string) error {
	if s.PublicDir == "" {
		// Not "public": that is build-site's default output, which wipes
		// its directory on every run.
		s.PublicDir = s.Instance.Path(".openlitfass-serve")
	}
	// work ends with the signal: builds, fetch runs and the update check.
	// lifetime ends only when the site's listener is closed.
	work, stopWork := context.WithCancel(ctx)
	defer stopWork()
	lifetime, endLifetime := context.WithCancel(context.WithoutCancel(ctx))
	defer endLifetime()
	s.lifetime = lifetime

	l, err := s.startListeners(ctx, addr)
	if err != nil {
		return err
	}
	s.startTasks(work)

	var runErr error
	select {
	case runErr = <-l.failed:
	case <-ctx.Done():
	}
	s.draining.Store(true)
	stopWork()
	s.log().Info("shutting down, /healthz answers 503")
	if runErr == nil {
		runErr = s.delayShutdown(l.failed)
	}
	if err := s.shutdown(l, endLifetime); runErr == nil {
		runErr = err
	}
	return runErr
}

// delayShutdown keeps everything serving for ShutdownDelay. A listener that
// fails in that time ends the wait; its error is returned.
func (s *Server) delayShutdown(failed <-chan error) error {
	if s.ShutdownDelay <= 0 {
		return nil
	}
	if s.current.Load() == nil {
		s.log().Info("no build to serve yet, no shutdown delay")
		return nil
	}
	after := s.after
	if after == nil {
		after = time.After
	}
	s.log().Info("shutdown delay, the site keeps serving", slog.Duration("delay", s.ShutdownDelay))
	select {
	case <-after(s.ShutdownDelay):
		return nil
	case err := <-failed:
		return err
	}
}

// shutdown closes the site's listener and waits for its requests, then for
// the background tasks, then closes the health and metrics listeners; all
// within shutdownTimeout. endLifetime is called once the site is closed.
func (s *Server) shutdown(l *listeners, endLifetime context.CancelFunc) error {
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	s.log().Info("closing the site's listener, waiting for open requests")
	result := l.site.Shutdown(ctx)
	endLifetime()

	done := make(chan struct{})
	go func() {
		s.tasks.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		s.log().Warn("shutdown: background tasks still running, giving up", slog.Duration("timeout", shutdownTimeout))
		if result == nil {
			result = errTasksRunning
		}
	}

	if l.health != nil || l.metrics != nil {
		s.log().Info("closing the health and metrics listeners")
	}
	for _, hs := range []*http.Server{l.metrics, l.health} {
		if hs == nil {
			continue
		}
		if err := hs.Shutdown(ctx); err != nil && result == nil {
			result = err
		}
	}
	l.serve.Wait()
	s.log().Info("shutdown complete")
	return result
}

// openListeners opens one listener per address, nil for an empty one. If one
// cannot be opened, those already open are closed again.
func (s *Server) openListeners(ctx context.Context, addrs ...string) ([]net.Listener, error) {
	listen := s.listen
	if listen == nil {
		listen = func(ctx context.Context, addr string) (net.Listener, error) {
			var lc net.ListenConfig
			return lc.Listen(ctx, "tcp", addr)
		}
	}
	lns := make([]net.Listener, len(addrs))
	for i, addr := range addrs {
		if addr == "" {
			continue
		}
		ln, err := listen(ctx, addr)
		if err != nil {
			for _, o := range lns[:i] {
				if o != nil {
					_ = o.Close()
				}
			}
			return nil, fmt.Errorf("listen on %s: %w", addr, err)
		}
		lns[i] = ln
	}
	return lns, nil
}

// startListeners opens the listeners and serves on them.
func (s *Server) startListeners(ctx context.Context, addr string) (*listeners, error) {
	metricsAddr := ""
	if s.metricsListenerOn() {
		metricsAddr = s.MetricsAddr
	}
	lns, err := s.openListeners(ctx, addr, s.HealthAddr, metricsAddr)
	if err != nil {
		return nil, err
	}
	ln, healthLn, metricsLn := lns[0], lns[1], lns[2]

	l := &listeners{failed: make(chan error, len(lns))}
	srv, limited := s.publicServer(ln)
	l.site = srv
	s.logProxyAdvice(ln.Addr())
	s.log().Info("serving", slog.String("instance", s.Instance.Config.Name), slog.String("addr", addr), slog.Int("max_connections", s.conns.Load().limit))
	l.start(srv, limited)
	s.logEndpoints()
	if metricsLn != nil {
		l.metrics = internalServer(metricsAddr, s.MetricsHandler(), s.log(), s.LogClientIP)
		l.start(l.metrics, metricsLn)
	}
	if healthLn != nil {
		l.health = internalServer(s.HealthAddr, s.HealthHandler(), s.log(), s.LogClientIP)
		s.log().Info("health check listening", slog.String("addr", s.HealthAddr), slog.String("paths", "/healthz /livez"))
		l.start(l.health, healthLn)
	}
	return l, nil
}

// start serves hs on ln until it is shut down.
func (l *listeners) start(hs *http.Server, ln net.Listener) {
	l.serve.Go(func() {
		if err := hs.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			l.failed <- err
		}
	})
}

// startTasks starts the update check, the first build and, after it, the
// fetch loop; all end with ctx.
func (s *Server) startTasks(ctx context.Context) {
	if update.Enabled(s.log()) {
		s.tasks.Go(func() { update.Run(ctx, s.log()) })
	}
	// One goroutine for both: two builds never run at the same time.
	s.tasks.Go(func() {
		s.firstBuild(ctx)
		if s.Interval > 0 {
			s.fetchLoop(ctx)
		}
	})
}

// firstBuild puts the existing data online.
func (s *Server) firstBuild(ctx context.Context) {
	if s.afterFirstBuild != nil {
		defer s.afterFirstBuild()
	}
	switch err := s.Rebuild(ctx); {
	case err == nil:
		s.log().Info("first build online")
	case interrupted(ctx, err):
		s.log().Info("first build interrupted by shutdown, nothing of it is served")
	default:
		s.log().Error("initial build from existing data failed", logging.Err(err))
	}
}

// fetchLoop fetches at once and then every Interval until ctx ends.
func (s *Server) fetchLoop(ctx context.Context) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			s.setStatus(func(st *Status) { st.NextFetch = nil })
			return
		case <-timer.C:
		}
		// Both may be ready at once; no new run once the shutdown started.
		if ctx.Err() != nil {
			continue
		}
		s.FetchAndRebuild(ctx)
		next := time.Now().Add(s.Interval)
		s.setStatus(func(st *Status) { st.NextFetch = &next })
		timer.Reset(s.Interval)
	}
}
