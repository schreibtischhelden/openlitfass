package app

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"openlitfass/backend/internal/instance"
)

// Types Go's built-in table lacks. Responses carry nosniff, so browsers
// need the right type.
func init() {
	_ = mime.AddExtensionType(".webmanifest", "application/manifest+json")
	_ = mime.AddExtensionType(".ics", "text/calendar; charset=utf-8")
}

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
	// Disable switches monitoring endpoints off (see Settings.Disabled).
	// With both endpoints of the metrics listener off, it is not started.
	Disable Endpoints
	// MaxConnections caps the open connections of the public listener (see
	// connLimiter); 0 means DefaultMaxConnections. The metrics listener has
	// its own port and is not part of the cap.
	MaxConnections int
	// MaxConnectionsPerClient caps the connections one public client address
	// may hold while the public listener is crowded (see connLimiter); 0
	// means no such limit.
	MaxConnectionsPerClient int
	// Options switches optional parts of the built site on (see
	// Settings.SiteOptions).
	Options SiteOptions
	// FetchSettings are passed to every fetch run (see Settings.Fetch).
	FetchSettings FetchSettings

	// limits are the timeouts of the site's listener; the zero value means
	// defaultServerLimits.
	limits serverLimits

	current atomic.Pointer[string] // live build directory
	policy  atomic.Pointer[string] // ContentPolicy of the live build
	conns   atomic.Pointer[connLimiter]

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
	st.Serving = s.current.Load() != nil
	return st
}

// Rebuild builds the site into a new directory and switches it live.
func (s *Server) Rebuild() error {
	if err := os.MkdirAll(s.PublicDir, 0o755); err != nil {
		return err
	}
	dir := filepath.Join(s.PublicDir, "build-"+time.Now().UTC().Format("20060102T150405.000000000"))
	if err := BuildSite(s.Instance, s.WebDir, dir, s.Options); err != nil {
		if err := os.RemoveAll(dir); err != nil {
			log.Printf("remove failed build %s: %v", dir, err)
		}
		s.mu.Lock()
		s.metrics.init()
		s.metrics.builds["failed"]++
		s.mu.Unlock()
		return err
	}
	if err := precompress(dir); err != nil {
		// The files without a .gz version are served as they are.
		log.Printf("compress build %s: %v", dir, err)
	}
	policy := ContentPolicy(fileExists(filepath.Join(dir, CustomScriptFile)))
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
		// Give in-flight requests a moment before removing the old build.
		go func(p string) {
			time.Sleep(30 * time.Second)
			removeBuild(p)
		}(*old)
	}
	s.cleanupStale(dir)
	return nil
}

// removeBuild deletes a build directory, but only one BuildSite created.
func removeBuild(dir string) {
	if _, err := os.Stat(filepath.Join(dir, BuildMarker)); err == nil {
		if err := os.RemoveAll(dir); err != nil {
			log.Printf("remove build %s: %v", dir, err)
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
				removeBuild(p)
			}
		}
	}
}

// FetchAndRebuild runs one fetch and, if anything was written, a rebuild.
func (s *Server) FetchAndRebuild(ctx context.Context) {
	res, err := Fetch(ctx, s.Instance, s.FetchSettings)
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
	s.mu.Unlock()
	if err != nil {
		log.Printf("fetch: %v", err)
		return
	}
	if !res.Written && s.current.Load() != nil {
		return // nothing new; keep serving the current build
	}
	if err := s.Rebuild(); err != nil {
		log.Printf("rebuild: %v (keeping the previous version online)", err)
		s.setStatus(func(st *Status) { st.LastError = "build: " + err.Error() })
	}
}

// Run serves on addr until ctx is cancelled. It builds from existing data
// first (so the site is up within seconds), then fetches right away and
// every Interval.
func (s *Server) Run(ctx context.Context, addr string) error {
	if s.PublicDir == "" {
		// Not "public": that is build-site's default output, which wipes
		// its directory on every run.
		s.PublicDir = s.Instance.Path(".openlitfass-serve")
	}
	if err := s.Rebuild(); err != nil {
		log.Printf("initial build from existing data failed: %v", err)
	}

	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	srv, limited := s.publicServer(ln)
	errc := make(chan error, 3)
	go func() {
		log.Printf("serving %q on %s, at most %d connections at a time", s.Instance.Config.Name, addr, s.conns.Load().limit)
		if err := srv.Serve(limited); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errc <- err
		}
	}()
	s.logEndpoints()
	var metricsSrv *http.Server
	if s.metricsListenerOn() {
		metricsSrv = internalServer(s.MetricsAddr, s.MetricsHandler())
		go func() {
			if err := metricsSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errc <- err
			}
		}()
	}

	var healthSrv *http.Server
	if s.HealthAddr != "" {
		healthLn, err := lc.Listen(ctx, "tcp", s.HealthAddr)
		if err != nil {
			return err
		}
		healthSrv = internalServer(s.HealthAddr, s.HealthHandler())
		go func() {
			log.Printf("health check on %s/healthz", s.HealthAddr)
			if err := healthSrv.Serve(healthLn); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errc <- err
			}
		}()
	}

	if UpdateCheckEnabled() {
		go runUpdateChecks(ctx, newUpdateChecker(), updateCheckDelay, updateCheckInterval)
	}

	if s.Interval > 0 {
		go func() {
			for {
				s.FetchAndRebuild(ctx)
				next := time.Now().Add(s.Interval)
				s.setStatus(func(st *Status) { st.NextFetch = &next })
				select {
				case <-ctx.Done():
					return
				case <-time.After(s.Interval):
				}
			}
		}()
	}

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	log.Printf("shutting down")
	if metricsSrv != nil {
		_ = metricsSrv.Shutdown(shutdown)
	}
	if healthSrv != nil {
		_ = healthSrv.Shutdown(shutdown)
	}
	return srv.Shutdown(shutdown)
}

// publicServer returns the server for the site and ln with the connection
// cap applied; the caller runs Serve with the two.
func (s *Server) publicServer(ln net.Listener) (*http.Server, net.Listener) {
	limiter := newConnLimiter(s.MaxConnections, s.MaxConnectionsPerClient)
	s.conns.Store(limiter)
	limits := s.limits
	if limits == (serverLimits{}) {
		limits = defaultServerLimits
	}
	srv := limits.server(limiter.handler(s.Handler()), limiter.crowded)
	srv.ConnState = limiter.track
	return srv, limiter.listener(ln)
}

// writeHealth answers a health check: 200 while a build is live, 503
// before the first one, with body as JSON.
func writeHealth(w http.ResponseWriter, serving bool, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if !serving {
		w.WriteHeader(http.StatusServiceUnavailable)
	}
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
		log.Printf("metrics and detailed status are off (set %s, e.g. :9090, to serve them on their own listener)", EnvMetricsAddr)
	case !s.metricsListenerOn():
		log.Printf("metrics and detailed status are switched off (%s, %s); not listening on %s", EnvMetrics, EnvDetailedStatus, s.MetricsAddr)
	case s.Disable.Metrics:
		log.Printf("detailed status on %s/healthz, metrics switched off (%s)", s.MetricsAddr, EnvMetrics)
	case s.Disable.DetailedStatus:
		log.Printf("metrics on %s/metrics, detailed status switched off (%s)", s.MetricsAddr, EnvDetailedStatus)
	default:
		log.Printf("metrics on %s/metrics, detailed status on %s/healthz", s.MetricsAddr, s.MetricsAddr)
	}
	if !s.Disable.PublicHealthz {
		return
	}
	if s.HealthAddr == "" {
		log.Printf("warning: no /healthz is served: it is switched off on the site's port (%s) and %s is not set; a container HEALTHCHECK will fail", EnvPublicHealthz, EnvHealthAddr)
	} else {
		log.Printf("/healthz is switched off on the site's port (%s); only %s serves it", EnvPublicHealthz, s.HealthAddr)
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
			writeHealth(w, st.Serving, st)
		})
	}
	return mux
}

// publicHealth answers /healthz the way anyone may see it: only whether
// the site is up.
func (s *Server) publicHealth(w http.ResponseWriter, _ *http.Request) {
	serving := s.current.Load() != nil
	writeHealth(w, serving, struct {
		Serving bool `json:"serving"`
	}{serving})
}

// HealthHandler serves the minimal /healthz and nothing else, for the
// listener of HealthAddr.
func (s *Server) HealthHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.publicHealth)
	return mux
}

// Handler serves the live build plus a minimal /healthz. Anyone can reach
// it, so /healthz says only whether the site is up; errors, failed sources
// and metrics stay on the metrics listener. With Disable.PublicHealthz,
// /healthz is an ordinary path of the site (404).
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	if !s.Disable.PublicHealthz {
		mux.HandleFunc("/healthz", s.publicHealth)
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
			strict := ContentPolicy(false)
			policy = &strict
		}
		securityHeaders(w, r.URL.Path, *policy)
		serveFile(w, r, noListing{http.Dir(*dir)})
	})
	return s.countRequests(checkRequest(mux))
}

// maxPathLen is far above any path of a build; longer ones are probes.
const maxPathLen = 2048

// checkRequest answers what the site never serves before it reaches the
// file system: methods other than GET and HEAD (405) and over-long paths
// (414; the file system would fail with "file name too long", which
// http.FileServer turns into 500).
func checkRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}
		if len(r.URL.Path) > maxPathLen {
			http.Error(w, http.StatusText(http.StatusRequestURITooLong), http.StatusRequestURITooLong)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// setCacheHeaders: data, the page itself, the manifest and the service
// worker must always be revalidated (they change with every build); other
// assets may be cached briefly. The service worker handles offline use.
func setCacheHeaders(w http.ResponseWriter, p string) {
	switch {
	case p == "/" || strings.HasSuffix(p, ".html") || strings.HasPrefix(p, "/data/") ||
		p == "/sw.js" || p == "/manifest.webmanifest":
		w.Header().Set("Cache-Control", "no-cache")
	default:
		w.Header().Set("Cache-Control", "public, max-age=3600")
	}
}

// noListing hides directory listings (e.g. /data/) and the build marker.
type noListing struct{ fs http.FileSystem }

func (n noListing) Open(name string) (http.File, error) {
	if strings.HasSuffix(name, "/"+BuildMarker) {
		return nil, fs.ErrNotExist
	}
	f, err := n.fs.Open(name)
	if errors.Is(err, syscall.ENAMETOOLONG) {
		// A path segment longer than the file system allows, within
		// maxPathLen: no such file, not a server error.
		return nil, fs.ErrNotExist
	}
	if err != nil {
		return nil, err
	}
	if st, err := f.Stat(); err == nil && st.IsDir() {
		idx, err := n.fs.Open(strings.TrimSuffix(name, "/") + "/index.html")
		if err != nil {
			_ = f.Close() // opened read-only; nothing to flush
			return nil, fs.ErrNotExist
		}
		_ = idx.Close() // only opened to check it exists
	}
	return f, nil
}
