// Package server serves one instance over HTTP (Server): it fetches on an
// interval, rebuilds the site and serves the live build, with the
// connection cap, the timeouts and the monitoring endpoints.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"openlitfass/backend/internal/app"
	"openlitfass/backend/internal/httpfetch"
	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/settings"
	"openlitfass/backend/internal/site"
	"openlitfass/backend/internal/sources"
	"openlitfass/backend/internal/update"
)

// Server runs one instance self-contained: it fetches on an interval,
// rebuilds the site and serves it over HTTP - "one instance per container",
// no CI or separate web server needed.
//
// Every build goes into a fresh directory under PublicDir and is switched
// live only when complete, so visitors never see a half-built site and a
// failed build leaves the previous version online.
type Server struct {
	Instance  instance.Instance
	WebDir    string        // core frontend (image: /opt/openlitfass/web)
	PublicDir string        // where builds go (default <instance>/.openlitfass-serve)
	Interval  time.Duration // fetch interval; 0 = never fetch, only serve
	// MetricsAddr, if set (e.g. ":9090"), serves /metrics and the full
	// status (/healthz) on a separate listener. They are never served next
	// to the site: they show the version, source names and errors, which
	// must not be public. Empty: neither is served.
	MetricsAddr string
	// HealthAddr, if set (e.g. "127.0.0.1:8081"), serves the same minimal
	// /healthz as the site on a listener of its own that is not part of the
	// connection cap, so a health check from the same machine or container
	// is answered while the site's listener is full. The image sets it for
	// its HEALTHCHECK.
	HealthAddr string
	// Disable switches monitoring endpoints off (see settings.Settings.Disabled).
	// With both endpoints of the metrics listener off, it is not started.
	Disable settings.Endpoints
	// MaxConnections caps the open connections of the public listener (see
	// connLimiter); 0 means settings.DefaultMaxConnections. The metrics listener has
	// its own port and is not part of the cap.
	MaxConnections int
	// MaxConnectionsPerClient caps the connections one public client address
	// may hold while the public listener is crowded (see connLimiter); 0
	// means no such limit.
	MaxConnectionsPerClient int
	// Options switches optional parts of the built site on (see
	// settings.Settings.SiteOptions).
	Options settings.SiteOptions
	// FetchSettings are passed to every fetch run (see settings.Settings.Fetch).
	FetchSettings settings.Fetch
	// Now is the clock of fetch runs and builds, in the instance timezone
	// (Instance.Location); nil means time.Now.
	Now func() time.Time

	// Limits are the timeouts and size limits of the site's listener (see
	// settings.Settings.Serve); the zero value means the defaults.
	Limits settings.ServeLimits
	// LogClientIP is how client addresses appear in the log:
	// settings.LogClientIPFull, ...Truncated or ...Off; empty means truncated.
	LogClientIP string
	// Log receives the log of the server, its fetch runs and builds; nil:
	// nothing is logged.
	Log *slog.Logger

	// limits override Limits in tests.
	limits serverLimits

	current atomic.Pointer[string] // live build directory
	policy  atomic.Pointer[string] // ContentPolicy of the live build
	conns   atomic.Pointer[connLimiter]
	// draining is set when shutdown starts: /healthz then answers 503 so a
	// load balancer stops sending visitors while open requests finish.
	draining atomic.Bool

	// lifetime ends when Run shuts down; background goroutines (the cleanup
	// of old builds) stop with it. nil means they only stop on their own.
	lifetime context.Context
	// tasks owns every goroutine Run starts; Run waits for it.
	tasks sync.WaitGroup

	// fetch replaces app.Fetch in tests.
	fetch func(context.Context, instance.Instance, settings.Fetch, func() time.Time) (app.FetchResult, error)
	// client makes the requests of every fetch run, so its per-host state
	// (Retry-After, robots.txt and tdmrep.json) carries over from run to run.
	clientOnce sync.Once
	client     *httpfetch.Client

	mu      sync.Mutex
	status  Status
	metrics metricsState
}

// Status is what /healthz on the metrics listener reports. The public
// /healthz only says whether the site is being served (see Handler).
type Status struct {
	Instance      string     `json:"instance"`
	Serving       bool       `json:"serving"`
	LastFetch     *time.Time `json:"lastFetch,omitempty"`
	LastFetchOK   bool       `json:"lastFetchOk"`
	LastError     string     `json:"lastError,omitempty"`
	Events        int        `json:"events"`
	FailedSources []string   `json:"failedSources,omitempty"`
	LastBuild     *time.Time `json:"lastBuild,omitempty"`
	NextFetch     *time.Time `json:"nextFetch,omitempty"`
}

func (s *Server) setStatus(f func(*Status)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(&s.status)
}

// Status returns a copy of the current status.
func (s *Server) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.status
	st.Instance = s.Instance.Config.Name
	st.Serving = s.serving()
	return st
}

// log is s.Log, or a logger that drops everything.
func (s *Server) log() *slog.Logger { return logging.OrDiscard(s.Log) }

// Rebuild builds the site into a new directory and switches it live.
func (s *Server) Rebuild() error {
	if err := os.MkdirAll(s.PublicDir, 0o755); err != nil {
		return fmt.Errorf("create build directory: %w", err)
	}
	dir := filepath.Join(s.PublicDir, "build-"+time.Now().UTC().Format("20060102T150405.000000000"))
	if err := site.Build(s.Instance, s.WebDir, dir, s.Options, s.clock(), s.log()); err != nil {
		if err := os.RemoveAll(dir); err != nil {
			s.log().Warn("failed build not removed", slog.String("dir", dir), logging.Err(err))
		}
		s.mu.Lock()
		s.metrics.init()
		s.metrics.builds["failed"]++
		s.mu.Unlock()
		return fmt.Errorf("build site: %w", err)
	}
	if old := s.current.Load(); old != nil {
		if err := keepModTimes(*old, dir); err != nil {
			// The other files have the time of this build: sent again, not stale.
			s.log().Warn("modification times not all kept", slog.String("dir", dir), logging.Err(err))
		}
	}
	if err := precompress(dir); err != nil {
		// The files without a .gz version are served as they are.
		s.log().Warn("build not fully compressed", slog.String("dir", dir), logging.Err(err))
	}
	_, statErr := os.Stat(filepath.Join(dir, site.CustomScriptFile))
	policy := site.ContentPolicy()
	if statErr == nil {
		policy = site.ContentPolicyWithCustomScript()
	}
	s.policy.Store(&policy)
	old := s.current.Swap(&dir)
	ev := s.loadEventStats()
	s.mu.Lock()
	now := time.Now()
	s.status.LastBuild = &now
	if ev.loaded {
		s.status.Events = ev.total
	}
	s.metrics.init()
	s.metrics.builds["ok"]++
	s.metrics.events = ev
	s.mu.Unlock()
	if old != nil && *old != dir {
		// Give in-flight requests a moment before removing the old build;
		// on shutdown there are none left, so it goes at once.
		p := *old
		s.tasks.Go(func() {
			select {
			case <-s.lifetimeDone():
			case <-time.After(oldBuildGrace):
			}
			removeBuild(p, s.log())
		})
	}
	s.cleanupStale(dir)
	return nil
}

// removeBuild deletes a build directory, but only one site.Build created.
func removeBuild(dir string, l *slog.Logger) {
	if _, err := os.Stat(filepath.Join(dir, site.BuildMarker)); err == nil {
		if err := os.RemoveAll(dir); err != nil {
			l.Warn("old build not removed", slog.String("dir", dir), logging.Err(err))
		}
	}
}

// cleanupStale removes leftover builds from earlier processes (crash,
// restart), keeping the live one.
func (s *Server) cleanupStale(live string) {
	entries, err := os.ReadDir(s.PublicDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		p := filepath.Join(s.PublicDir, e.Name())
		if e.IsDir() && strings.HasPrefix(e.Name(), "build-") && p != live {
			if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > time.Minute {
				removeBuild(p, s.log())
			}
		}
	}
}

// FetchAndRebuild runs one fetch and, if anything was written, a rebuild.
func (s *Server) FetchAndRebuild(ctx context.Context) {
	counted := false
	defer func() {
		if p := recover(); p != nil {
			s.log().Error("fetch run panicked", slog.Any("panic", p), slog.String("stack", string(debug.Stack())))
			s.recordPanickedRun(fmt.Sprintf("panic: %v", p))
			if !counted {
				s.countFailedRun()
			}
		}
	}()
	fetch := s.fetch
	if fetch == nil {
		s.clientOnce.Do(func() { s.client = httpfetch.New() })
		fetch = func(ctx context.Context, inst instance.Instance, cfg settings.Fetch, now func() time.Time) (app.FetchResult, error) {
			return app.Fetch(ctx, s.client, inst, cfg, now, s.log())
		}
	}
	res, err := fetch(ctx, s.Instance, s.FetchSettings, s.clock())
	if errors.Is(err, sources.ErrShutdown) {
		s.log().Info("fetch cancelled by shutdown, nothing written")
		return
	}
	s.setStatus(func(st *Status) {
		now := time.Now()
		st.LastFetch = &now
		st.LastFetchOK = err == nil && res.Written
		st.FailedSources = res.Failed
		st.LastError = ""
		if err != nil {
			st.LastError = err.Error()
		}
		if res.Written {
			st.Events = res.Events
		}
	})
	s.mu.Lock()
	s.metrics.init()
	s.metrics.fetchRuns[fetchResultLabel(res, err)]++
	r := res
	s.metrics.lastFetch = &r
	counted = true
	s.mu.Unlock()
	if err != nil {
		s.log().Error("fetch failed", logging.Err(err))
		return
	}
	if !res.Written && s.current.Load() != nil {
		return // nothing new; keep serving the current build
	}
	if err := s.Rebuild(); err != nil {
		s.log().Error("rebuild failed, keeping the previous version online", logging.Err(err))
		s.setStatus(func(st *Status) { st.LastError = "build: " + err.Error() })
	}
}

// shutdownTimeout bounds the shutdown of Run. Shorter than the 10 s grace
// period Docker gives a container before SIGKILL, so the process ends on
// its own terms.
const shutdownTimeout = 8 * time.Second

// oldBuildGrace is how long the previous build stays on disk after a new
// one went live, for requests still being served from it.
const oldBuildGrace = 30 * time.Second

// lifetimeDone is closed when Run shuts down; never, if Run is not running.
func (s *Server) lifetimeDone() <-chan struct{} {
	if s.lifetime == nil {
		return nil
	}
	return s.lifetime.Done()
}

// Run serves on addr until ctx is cancelled. It builds from existing data
// first (so the site is up within seconds), then fetches right away and
// every Interval.
//
// On shutdown a running fetch is cancelled and writes nothing (see
// app.Fetch); Run waits for every goroutine it started and returns within
// shutdownTimeout.
//
//nolint:funlen,gocognit // existing code over the size and complexity limits, reduced on its next change (#238)
func (s *Server) Run(ctx context.Context, addr string) error {
	if s.PublicDir == "" {
		// Not "public": that is build-site's default output, which wipes
		// its directory on every run.
		s.PublicDir = s.Instance.Path(".openlitfass-serve")
	}
	// Ends with Run, also on an error of a listener, and stops everything
	// started below.
	ctx, stopAll := context.WithCancel(ctx)
	defer stopAll()
	s.lifetime = ctx
	if err := s.Rebuild(); err != nil {
		s.log().Error("initial build from existing data failed", logging.Err(err))
	}

	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", addr)
	if err != nil {
		s.tasks.Wait()
		return fmt.Errorf("listen on %s: %w", addr, err)
	}
	var healthLn net.Listener
	if s.HealthAddr != "" {
		if healthLn, err = lc.Listen(ctx, "tcp", s.HealthAddr); err != nil {
			_ = ln.Close()
			s.tasks.Wait()
			return fmt.Errorf("listen on %s: %w", s.HealthAddr, err)
		}
	}

	srv, limited := s.publicServer(ln)
	s.logProxyAdvice(ln.Addr())
	errc := make(chan error, 3)
	s.tasks.Go(func() {
		s.log().Info("serving", slog.String("instance", s.Instance.Config.Name), slog.String("addr", addr), slog.Int("max_connections", s.conns.Load().limit))
		if err := srv.Serve(limited); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errc <- err
		}
	})
	s.logEndpoints()
	var metricsSrv *http.Server
	if s.metricsListenerOn() {
		metricsSrv = internalServer(s.MetricsAddr, s.MetricsHandler(), s.log(), s.LogClientIP)
		s.tasks.Go(func() {
			if err := metricsSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errc <- err
			}
		})
	}

	var healthSrv *http.Server
	if healthLn != nil {
		healthSrv = internalServer(s.HealthAddr, s.HealthHandler(), s.log(), s.LogClientIP)
		s.tasks.Go(func() {
			s.log().Info("health check listening", slog.String("addr", s.HealthAddr), slog.String("paths", "/healthz /livez"))
			if err := healthSrv.Serve(healthLn); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errc <- err
			}
		})
	}

	if update.Enabled(s.log()) {
		s.tasks.Go(func() { update.Run(ctx, s.log()) })
	}

	if s.Interval > 0 {
		s.tasks.Go(func() {
			timer := time.NewTimer(0)
			defer timer.Stop()
			for {
				s.FetchAndRebuild(ctx)
				next := time.Now().Add(s.Interval)
				s.setStatus(func(st *Status) { st.NextFetch = &next })
				timer.Reset(s.Interval)
				select {
				case <-ctx.Done():
					return
				case <-timer.C:
				}
			}
		})
	}

	var runErr error
	select {
	case runErr = <-errc:
	case <-ctx.Done():
	}
	s.log().Info("shutting down")
	s.draining.Store(true)
	stopAll()
	shutdown, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	for _, hs := range []*http.Server{metricsSrv, healthSrv, srv} {
		if hs == nil {
			continue
		}
		if err := hs.Shutdown(shutdown); err != nil && runErr == nil {
			runErr = err
		}
	}
	done := make(chan struct{})
	go func() {
		s.tasks.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-shutdown.Done():
		s.log().Warn("shutdown: background tasks still running, giving up", slog.Duration("timeout", shutdownTimeout))
		if runErr == nil {
			runErr = shutdown.Err()
		}
	}
	return runErr
}

// logProxyAdvice says at start-up that serve belongs behind a reverse proxy
// when the site's listener is reachable from other machines.
func (s *Server) logProxyAdvice(a net.Addr) {
	if ap, err := netip.ParseAddrPort(a.String()); err == nil && ap.Addr().IsLoopback() {
		return
	}
	s.log().Info("serve is meant to run behind a reverse proxy or CDN (HTTPS, access control, limits per address), not directly on the internet", slog.String("reachable_on", a.String()))
}

// publicServer returns the server for the site and ln with the connection
// cap applied; the caller runs Serve with the two.
func (s *Server) publicServer(ln net.Listener) (*http.Server, net.Listener) {
	limiter := newConnLimiter(s.MaxConnections, s.MaxConnectionsPerClient)
	s.conns.Store(limiter)
	limiter.logIP = s.LogClientIP
	limiter.log = s.log()
	limits := s.limits
	if limits == (serverLimits{}) {
		if s.Limits == (settings.ServeLimits{}) {
			limits = defaultServerLimits
		} else {
			limits = limitsFrom(s.Limits)
		}
	}
	srv := limits.server(limiter.handler(s.Handler()), limiter.crowded)
	srv.ConnState = limiter.track
	srv.ErrorLog = serverErrorLog(s.log(), s.LogClientIP)
	return srv, limiter.listener(ln)
}

// writeHealth answers a health check with the status code and body as
// JSON.
func writeHealth(w http.ResponseWriter, code int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(body)
}

// metricsListenerOn reports whether Run starts the metrics listener: it
// needs an address and at least one endpoint that is not switched off.
func (s *Server) metricsListenerOn() bool {
	return s.MetricsAddr != "" && (!s.Disable.Metrics || !s.Disable.DetailedStatus)
}

// logEndpoints says at start-up which monitoring endpoints are served
// where, and warns when no /healthz is left for a health check.
func (s *Server) logEndpoints() {
	switch {
	case s.MetricsAddr == "":
		s.log().Info("metrics and detailed status are off, set the variable (e.g. :9090) to serve them on their own listener", slog.String("env", settings.EnvMetricsAddr))
	case !s.metricsListenerOn():
		s.log().Info("metrics and detailed status are switched off, metrics listener not started", slog.String("addr", s.MetricsAddr), slog.String("env", settings.EnvMetrics+", "+settings.EnvDetailedStatus))
	case s.Disable.Metrics:
		s.log().Info("metrics listener: detailed status on /healthz, metrics switched off", slog.String("addr", s.MetricsAddr), slog.String("env", settings.EnvMetrics))
	case s.Disable.DetailedStatus:
		s.log().Info("metrics listener: metrics on /metrics, detailed status switched off", slog.String("addr", s.MetricsAddr), slog.String("env", settings.EnvDetailedStatus))
	default:
		s.log().Info("metrics listener: metrics on /metrics, detailed status on /healthz", slog.String("addr", s.MetricsAddr))
	}
	if !s.Disable.PublicHealthz {
		return
	}
	if s.HealthAddr == "" {
		s.log().Warn("no /healthz is served: it is switched off on the site's port and no health listener is set, a container HEALTHCHECK will fail", slog.String("env", settings.EnvPublicHealthz), slog.String("health_env", settings.EnvHealthAddr))
	} else {
		s.log().Info("/healthz is switched off on the site's port, only the health listener serves it", slog.String("env", settings.EnvPublicHealthz), slog.String("addr", s.HealthAddr))
	}
}

// MetricsHandler serves /metrics and the full status at /healthz, each
// unless switched off (Disable). It belongs on the separate listener
// (MetricsAddr), never on the public one.
func (s *Server) MetricsHandler() http.Handler {
	mux := http.NewServeMux()
	if !s.Disable.Metrics {
		mux.Handle("/metrics", s.metricsHandler())
	}
	if !s.Disable.DetailedStatus {
		mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
			st := s.Status()
			code := http.StatusServiceUnavailable
			if st.Serving {
				code = http.StatusOK
			}
			writeHealth(w, code, st)
		})
	}
	return mux
}

// serving reports whether the site is ready for visitors: a build is live
// and shutdown has not started.
func (s *Server) serving() bool {
	return s.current.Load() != nil && !s.draining.Load()
}

// publicLive answers /livez: 200 as long as the process runs and can
// answer, independent of builds and shutdown (liveness).
func (s *Server) publicLive(w http.ResponseWriter, _ *http.Request) {
	writeHealth(w, http.StatusOK, struct {
		Alive bool `json:"alive"`
	}{true})
}

// publicHealth answers /healthz the way anyone may see it: only whether
// the site is up (503 before the first build and once shutdown has started).
func (s *Server) publicHealth(w http.ResponseWriter, _ *http.Request) {
	serving, code := s.serving(), http.StatusServiceUnavailable
	if serving {
		code = http.StatusOK
	}
	writeHealth(w, code, struct {
		Serving bool `json:"serving"`
	}{serving})
}

// HealthHandler serves the minimal /healthz and /livez and nothing else, for the
// listener of HealthAddr.
func (s *Server) HealthHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.publicHealth)
	mux.HandleFunc("/livez", s.publicLive)
	return mux
}

// Handler serves the live build plus a minimal /healthz. Anyone can reach
// it, so /healthz says only whether the site is up; errors, failed sources
// and metrics stay on the metrics listener. With Disable.PublicHealthz,
// /healthz and /livez are ordinary paths of the site (404).
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	if !s.Disable.PublicHealthz {
		mux.HandleFunc("/healthz", s.publicHealth)
		mux.HandleFunc("/livez", s.publicLive)
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		dir := s.current.Load()
		if dir == nil {
			http.Error(w, "Die Seite wird gerade gebaut. Bitte gleich noch einmal versuchen.", http.StatusServiceUnavailable)
			return
		}
		setCacheHeaders(w, r.URL.Path)
		policy := s.policy.Load()
		if policy == nil {
			strict := site.ContentPolicy()
			policy = &strict
		}
		securityHeaders(w, r.URL.Path, *policy)
		serveFile(w, r, noListing{http.Dir(*dir)})
	})
	return s.countRequests(checkRequest(mux))
}

// clock is Now, or time.Now if it is not set.
func (s *Server) clock() func() time.Time {
	if s.Now != nil {
		return s.Now
	}
	return time.Now
}

// recordPanickedRun marks the run that just panicked as failed in the
// status. The short message goes into the status, the stack only into the
// log.
func (s *Server) recordPanickedRun(msg string) {
	s.setStatus(func(st *Status) {
		now := time.Now()
		st.LastFetch = &now
		st.LastFetchOK = false
		st.LastError = msg
	})
}

// countFailedRun counts a run as failed in the metrics.
func (s *Server) countFailedRun() {
	s.mu.Lock()
	s.metrics.init()
	s.metrics.fetchRuns["error"]++
	s.mu.Unlock()
}
