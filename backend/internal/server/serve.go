// Package server serves one instance over HTTP (Server): it fetches on an
// interval, rebuilds the site and serves the live build, with the
// connection cap, the timeouts and the monitoring endpoints.
package server

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"openlitfass/backend/internal/app"
	"openlitfass/backend/internal/httpfetch"
	"openlitfass/backend/internal/i18n"
	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/settings"
	"openlitfass/backend/internal/site"
	"openlitfass/backend/internal/sources"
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
	// ShutdownDelay is how long the site still serves after ctx of Run is
	// cancelled, while /healthz already answers 503 (see Run); 0: not at all.
	ShutdownDelay time.Duration
	// Log receives the log of the server, its fetch runs and builds; nil:
	// nothing is logged.
	Log *slog.Logger

	// limits override Limits in tests.
	limits serverLimits

	current  atomic.Pointer[string]        // live build directory
	policies atomic.Pointer[site.Policies] // policies of the live build
	conns    atomic.Pointer[connLimiter]
	// draining is set when shutdown starts: /healthz then answers 503 so a
	// load balancer stops sending visitors while the site still serves them.
	draining atomic.Bool

	// lifetime ends when Run has closed the site's listener, so no request
	// reads an old build any more; the cleanup of old builds stops waiting
	// then. nil means it only stops on its own.
	lifetime context.Context
	// tasks owns every goroutine Run starts; Run waits for it.
	tasks sync.WaitGroup

	// listen and after replace net.ListenConfig.Listen and time.After in
	// tests.
	listen func(ctx context.Context, addr string) (net.Listener, error)
	after  func(time.Duration) <-chan time.Time

	// afterFirstBuild, set in tests, is called when the first build of Run
	// has ended, however it ended.
	afterFirstBuild func()

	// policiesOf replaces site.PoliciesOf in tests.
	policiesOf func(instance.Instance, string, string) (site.Policies, error)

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

// Rebuild builds the site into a new directory and switches it live. Once
// ctx is cancelled, the build stops and Rebuild returns an error that wraps
// ctx.Err(); the live build stays as it is. What was built so far is never
// served and is removed by a later build (cleanupStale), not now: on slow
// storage that would hold up a shutdown.
func (s *Server) Rebuild(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(s.PublicDir, 0o755); err != nil {
		return fmt.Errorf("create build directory: %w", err)
	}
	dir := filepath.Join(s.PublicDir, "build-"+time.Now().UTC().Format("20060102T150405.000000000"))
	policies, err := s.buildInto(ctx, dir)
	if err != nil {
		if !interrupted(ctx, err) {
			s.discardBuild(ctx, dir)
		}
		return err
	}
	s.policies.Store(&policies)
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
		// once the site is closed there are none left, so it goes at once.
		p := *old
		s.tasks.Go(func() {
			// Not ctx: the old build is also removed at shutdown, if that
			// is quick enough.
			removal, cancel := s.removalContext()
			defer cancel()
			select {
			case <-s.lifetimeDone():
			case <-time.After(oldBuildGrace):
			}
			removeBuild(removal, p, s.log())
		})
	}
	s.cleanupStale(ctx, dir)
	return nil
}

// interrupted reports whether err is the cancellation of ctx rather than a
// failure of its own.
func interrupted(ctx context.Context, err error) bool {
	return ctx.Err() != nil && errors.Is(err, ctx.Err())
}

// removalContext is cancelled removalBudget after the site's listener is
// closed, so that removing an old build cannot hold up the shutdown until
// it fails.
func (s *Server) removalContext() (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	if s.lifetime == nil {
		return ctx, cancel
	}
	stop := context.AfterFunc(s.lifetime, func() {
		select {
		case <-ctx.Done():
		case <-time.After(removalBudget):
			cancel()
		}
	})
	return ctx, func() {
		stop()
		cancel()
	}
}

// buildInto builds the site into dir, ready to be served, and returns its
// policies.
func (s *Server) buildInto(ctx context.Context, dir string) (site.Policies, error) {
	if err := site.Build(ctx, s.Instance, s.WebDir, dir, s.Options, s.clock(), s.log()); err != nil {
		return site.Policies{}, fmt.Errorf("build site: %w", err)
	}
	if old := s.current.Load(); old != nil {
		if err := keepModTimes(ctx, *old, dir); err != nil && !interrupted(ctx, err) {
			// The other files have the time of this build: sent again, not stale.
			s.log().Warn("modification times not all kept", slog.String("dir", dir), logging.Err(err))
		}
	}
	if err := precompress(ctx, dir); err != nil && !interrupted(ctx, err) {
		// The files without a .gz version are served as they are.
		s.log().Warn("build not fully compressed", slog.String("dir", dir), logging.Err(err))
	}
	policiesOf := s.policiesOf
	if policiesOf == nil {
		policiesOf = site.PoliciesOf
	}
	policies, err := policiesOf(s.Instance, s.WebDir, dir)
	if err != nil {
		return site.Policies{}, fmt.Errorf("content security policy: %w", err)
	}
	// Once cancelled, nothing goes live: the two steps above may have
	// stopped half-way.
	if err := ctx.Err(); err != nil {
		return site.Policies{}, err
	}
	return policies, nil
}

// discardBuild removes the directory of a failed build and counts it.
func (s *Server) discardBuild(ctx context.Context, dir string) {
	if err := removeTree(ctx, dir); err != nil && !interrupted(ctx, err) {
		s.log().Warn("failed build not removed", slog.String("dir", dir), logging.Err(err))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.metrics.init()
	s.metrics.builds["failed"]++
}

// removeBuild deletes a build directory, but only one site.Build created.
// The marker goes last: what a cancelled removal leaves is still known to be
// a build and goes the next time.
func removeBuild(ctx context.Context, dir string, l *slog.Logger) {
	if _, err := os.Stat(filepath.Join(dir, site.BuildMarker)); err != nil {
		return
	}
	if err := removeTree(ctx, dir, site.BuildMarker); err != nil && !interrupted(ctx, err) {
		l.Warn("old build not removed", slog.String("dir", dir), logging.Err(err))
	}
}

// removeTree deletes dir with everything in it, the files named in last
// after all others. Unlike os.RemoveAll it stops between two files once ctx
// is cancelled.
func removeTree(ctx context.Context, dir string, last ...string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if slices.Contains(last, e.Name()) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		p := filepath.Join(dir, e.Name())
		if e.IsDir() {
			err = removeTree(ctx, p)
		} else {
			err = os.Remove(p)
		}
		if err != nil {
			return err
		}
	}
	for _, name := range last {
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return os.Remove(dir)
}

// cleanupStale removes leftover builds from earlier processes (crash,
// restart, a build or removal cut short by a shutdown), keeping the live
// one.
func (s *Server) cleanupStale(ctx context.Context, live string) {
	entries, err := os.ReadDir(s.PublicDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		p := filepath.Join(s.PublicDir, e.Name())
		if e.IsDir() && strings.HasPrefix(e.Name(), "build-") && p != live {
			if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > time.Minute {
				removeBuild(ctx, p, s.log())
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
	if err := s.Rebuild(ctx); err != nil {
		if interrupted(ctx, err) {
			s.log().Info("rebuild interrupted by shutdown, the previous version stays; the unfinished build is not served")
			return
		}
		s.log().Error("rebuild failed, keeping the previous version online", logging.Err(err))
		s.setStatus(func(st *Status) { st.LastError = "build: " + err.Error() })
	}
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
	limiter.refusal = refusalWith(s.errorText("backend.server.tooManyConnections"))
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

// rewrites are the addresses that serve answers with a redirect. Without a
// catalogue, which every build needs too, there are none.
func (s *Server) rewrites() []site.Rewrite {
	language, further := s.Instance.Config.Language, s.Instance.Config.Languages
	if s.Options.Language != "" {
		language, further = s.Options.Language, s.Options.Languages
	}
	rewrites, err := site.Rewrites(s.WebDir, s.Instance.SiteDir(), language, further)
	if err != nil {
		s.log().Warn("no redirects to the addresses in use", logging.Err(err))
	}
	return rewrites
}

// errorText is the text of a 503 in the language of the site, which
// site.Build resolves in the same way. Without a
// catalogue, which every build needs too, it is the general one.
func (s *Server) errorText(key string) string {
	texts, err := i18n.Load(s.WebDir, cmp.Or(s.Options.Language, s.Instance.Config.Language, instance.DefaultLanguage))
	if err != nil {
		s.log().Warn("no texts for error messages", logging.Err(err))
		return http.StatusText(http.StatusServiceUnavailable)
	}
	return texts.T(key)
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
	building := s.errorText("backend.server.building")
	rewrites := s.rewrites()
	mux := http.NewServeMux()
	if !s.Disable.PublicHealthz {
		mux.HandleFunc("/healthz", s.publicHealth)
		mux.HandleFunc("/livez", s.publicLive)
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		dir := s.current.Load()
		if dir == nil {
			http.Error(w, building, http.StatusServiceUnavailable)
			return
		}
		setCacheHeaders(w, r.URL.Path)
		if redirect(w, r, rewrites) {
			return
		}
		policies := s.policies.Load()
		if policies == nil {
			policies = &site.Policies{}
		}
		securityHeaders(w, r.URL.Path, policies.For(r.URL.Path))
		serveFile(w, r, noListing{http.Dir(*dir)})
	})
	return s.countRequests(checkRequest(underBasePath(basePath(s.Instance.Config.BaseURL), mux)))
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
