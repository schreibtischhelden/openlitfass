package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"openlitfass/backend/internal/app"
	"openlitfass/backend/internal/httpfetch"
	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/settings"
	"openlitfass/backend/internal/site"
)

// testInstance creates a minimal instance + web dir in a temp dir.
func testInstance(t *testing.T) (instance.Instance, string) {
	t.Helper()
	root := t.TempDir()
	instDir := filepath.Join(root, "inst")
	web := filepath.Join(root, "web")
	for _, d := range []string{filepath.Join(instDir, "data"), filepath.Join(web, "js"), filepath.Join(web, "locales")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	files := map[string]string{
		filepath.Join(instDir, "instance.json"):       `{"name":"test.events"}`,
		filepath.Join(instDir, "data", "events.json"): `{"events":[]}`,
		filepath.Join(web, "index.html"):              `<html><title>{{.Title}}</title>{{.Logo}}</html>`,
		filepath.Join(web, "locales", "en.json"):      `{"backend.server.building":"Just a moment."}`,
		filepath.Join(web, "logo.svg"):                `<svg></svg>`,
		filepath.Join(web, "sw.js"):                   `const CACHE = "x-__BUILD_ID__";`,
		filepath.Join(web, "js", "app.js"):            `// app`,
	}
	for p, c := range files {
		if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	inst, err := instance.Load(instDir)
	if err != nil {
		t.Fatal(err)
	}
	return inst, web
}

func get(t *testing.T, h http.Handler, path string) *http.Response {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec.Result()
}

func TestServerServesAndSwapsBuilds(t *testing.T) {
	inst, web := testInstance(t)
	s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public")}
	h := s.Handler()

	before := get(t, h, "/")
	if body, _ := io.ReadAll(before.Body); before.StatusCode != http.StatusServiceUnavailable || string(body) != "Just a moment.\n" {
		t.Errorf("before the first build: %d %q, want 503 with the text of the catalogue", before.StatusCode, body)
	}

	if err := s.Rebuild(t.Context()); err != nil {
		t.Fatal(err)
	}
	first := *s.current.Load()
	r := get(t, h, "/")
	body, _ := io.ReadAll(r.Body)
	if r.StatusCode != 200 || !strings.Contains(string(body), "<title>test.events</title>") {
		t.Fatalf("index: %d %s", r.StatusCode, body)
	}
	if cc := r.Header.Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("index Cache-Control = %q", cc)
	}
	if cc := get(t, h, "/js/app.js").Header.Get("Cache-Control"); !strings.Contains(cc, "max-age") {
		t.Errorf("asset Cache-Control = %q", cc)
	}
	if cc := get(t, h, "/data/events.json").Header.Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("data Cache-Control = %q", cc)
	}
	if code := get(t, h, "/data/").StatusCode; code != http.StatusNotFound {
		t.Errorf("directory listing should be hidden, got %d", code)
	}
	if code := get(t, h, "/"+site.BuildMarker).StatusCode; code != http.StatusNotFound {
		t.Errorf("build marker should be hidden, got %d", code)
	}

	// A failed build keeps the previous version online.
	s.WebDir = filepath.Join(web, "missing")
	if err := s.Rebuild(t.Context()); err == nil {
		t.Fatal("build with a missing web dir should fail")
	}
	if *s.current.Load() != first || get(t, h, "/").StatusCode != 200 {
		t.Error("failed build must not replace the live one")
	}

	// A good build switches over.
	s.WebDir = web
	if err := s.Rebuild(t.Context()); err != nil {
		t.Fatal(err)
	}
	if *s.current.Load() == first {
		t.Error("rebuild should switch to a new directory")
	}
}

func TestRebuildDiscardsTheBuildWhenThePoliciesFail(t *testing.T) {
	// Arrange: a live build, then a failing policy step
	inst, web := testInstance(t)
	s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public")}
	if err := s.Rebuild(t.Context()); err != nil {
		t.Fatal(err)
	}
	live := *s.current.Load()
	broken := errors.New("broken policy")
	s.policiesOf = func(instance.Instance, string, string) (site.Policies, error) {
		return site.Policies{}, broken
	}

	// Act
	err := s.Rebuild(t.Context())

	// Assert
	if !errors.Is(err, broken) {
		t.Errorf("Rebuild = %v, want %v", err, broken)
	}
	if got := *s.current.Load(); got != live {
		t.Errorf("live build = %s, want still %s", got, live)
	}
	entries, err := os.ReadDir(s.PublicDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("%d build directories, want only the live one", len(entries))
	}
	if got := s.metrics.builds["failed"]; got != 1 {
		t.Errorf("failed builds = %d, want 1", got)
	}
}

func TestPublicHealthzSaysOnlyWhetherTheSiteIsUp(t *testing.T) {
	// Arrange: a server whose status holds details an attacker could use.
	inst, web := testInstance(t)
	s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public")}
	now := time.Now()
	s.setStatus(func(st *Status) {
		st.LastFetch = &now
		st.LastError = "dial tcp 10.0.0.5:443: refused"
		st.FailedSources = []string{"brot"}
	})
	h := s.Handler()

	// Act
	before := get(t, h, "/healthz")
	beforeBody, _ := io.ReadAll(before.Body)
	if err := s.Rebuild(t.Context()); err != nil {
		t.Fatal(err)
	}
	after := get(t, h, "/healthz")
	afterBody, _ := io.ReadAll(after.Body)

	// Assert
	if before.StatusCode != http.StatusServiceUnavailable || strings.TrimSpace(string(beforeBody)) != `{"serving":false}` {
		t.Errorf("before the first build: %d %s", before.StatusCode, beforeBody)
	}
	if after.StatusCode != http.StatusOK || strings.TrimSpace(string(afterBody)) != `{"serving":true}` {
		t.Errorf("after the build: %d %s", after.StatusCode, afterBody)
	}
	if cc := after.Header.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q", cc)
	}
}

func TestMetricsListenerHealthzReportsFullStatus(t *testing.T) {
	// Arrange
	inst, web := testInstance(t)
	s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public"), MetricsAddr: ":0"}
	s.setStatus(func(st *Status) {
		st.LastError = "boom"
		st.FailedSources = []string{"brot"}
	})
	h := s.MetricsHandler()

	// Act
	before := get(t, h, "/healthz")
	if err := s.Rebuild(t.Context()); err != nil {
		t.Fatal(err)
	}
	after := get(t, h, "/healthz")
	var st Status
	err := json.NewDecoder(after.Body).Decode(&st)

	// Assert
	if before.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("before the first build: %d, want 503", before.StatusCode)
	}
	if err != nil || after.StatusCode != http.StatusOK {
		t.Fatalf("after the build: %d %v", after.StatusCode, err)
	}
	if !st.Serving || st.Instance != "test.events" || st.LastError != "boom" ||
		len(st.FailedSources) != 1 || st.FailedSources[0] != "brot" || st.LastBuild == nil {
		t.Errorf("status = %+v", st)
	}
}

func TestPublicHealthzCanBeSwitchedOff(t *testing.T) {
	// Arrange
	inst, web := testInstance(t)
	s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public"), Disable: settings.Endpoints{PublicHealthz: true}}
	if err := s.Rebuild(t.Context()); err != nil {
		t.Fatal(err)
	}

	// Act
	site := get(t, s.Handler(), "/healthz")
	siteBody, _ := io.ReadAll(site.Body)
	health := get(t, s.HealthHandler(), "/healthz")

	// Assert: the site answers like for any missing file; the health
	// listener, which the image's HEALTHCHECK uses, still answers.
	if site.StatusCode != http.StatusNotFound || strings.Contains(string(siteBody), "serving") {
		t.Errorf("/healthz on the site = %d %s, want 404", site.StatusCode, siteBody)
	}
	if health.StatusCode != http.StatusOK {
		t.Errorf("/healthz on the health listener = %d, want 200", health.StatusCode)
	}
}

func TestMetricsListenerEndpointsCanBeSwitchedOff(t *testing.T) {
	tests := []struct {
		name        string
		disable     settings.Endpoints
		wantMetrics int
		wantHealthz int
	}{
		{"both on", settings.Endpoints{}, http.StatusOK, http.StatusOK},
		{"metrics off", settings.Endpoints{Metrics: true}, http.StatusNotFound, http.StatusOK},
		{"detailed status off", settings.Endpoints{DetailedStatus: true}, http.StatusOK, http.StatusNotFound},
		{"public healthz off leaves the metrics listener alone", settings.Endpoints{PublicHealthz: true}, http.StatusOK, http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			inst, web := testInstance(t)
			s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public"), MetricsAddr: ":0", Disable: tt.disable}
			if err := s.Rebuild(t.Context()); err != nil {
				t.Fatal(err)
			}
			h := s.MetricsHandler()

			// Act
			metrics := get(t, h, "/metrics")
			healthz := get(t, h, "/healthz")

			// Assert
			if metrics.StatusCode != tt.wantMetrics || healthz.StatusCode != tt.wantHealthz {
				t.Errorf("/metrics = %d (want %d), /healthz = %d (want %d)", metrics.StatusCode, tt.wantMetrics, healthz.StatusCode, tt.wantHealthz)
			}
		})
	}
}

func TestMetricsListenerStartsOnlyWithSomethingToServe(t *testing.T) {
	tests := []struct {
		name    string
		addr    string
		disable settings.Endpoints
		want    bool
		wantLog string
	}{
		{"no address", "", settings.Endpoints{}, false, "metrics and detailed status are off"},
		{"both on", ":9090", settings.Endpoints{}, true, `msg="metrics listener: metrics on /metrics, detailed status on /healthz" addr=:9090`},
		{"metrics off", ":9090", settings.Endpoints{Metrics: true}, true, "metrics switched off"},
		{"detailed status off", ":9090", settings.Endpoints{DetailedStatus: true}, true, "detailed status switched off"},
		{"both off", ":9090", settings.Endpoints{Metrics: true, DetailedStatus: true}, false, `metrics listener not started" addr=:9090`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			logger, logs := captureLog()
			s := &Server{MetricsAddr: tt.addr, Disable: tt.disable, Log: logger}

			// Act
			on := s.metricsListenerOn()
			s.logEndpoints()

			// Assert
			if on != tt.want {
				t.Errorf("metricsListenerOn() = %t, want %t", on, tt.want)
			}
			if !strings.Contains(logs.String(), tt.wantLog) {
				t.Errorf("log = %s\nmissing %q", logs, tt.wantLog)
			}
		})
	}
}

func TestLogEndpointsWarnsWhenNoHealthzIsLeft(t *testing.T) {
	tests := []struct {
		name       string
		healthAddr string
		disable    settings.Endpoints
		wantWarn   bool
	}{
		{"public healthz on", "", settings.Endpoints{}, false},
		{"public healthz off, health listener on", "127.0.0.1:8081", settings.Endpoints{PublicHealthz: true}, false},
		{"public healthz off, no health listener", "", settings.Endpoints{PublicHealthz: true}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			logger, logs := captureLog()
			s := &Server{HealthAddr: tt.healthAddr, Disable: tt.disable, Log: logger}

			// Act
			s.logEndpoints()

			// Assert
			if warned := strings.Contains(logs.String(), `level=WARN msg="no /healthz`); warned != tt.wantWarn {
				t.Errorf("warning = %t, want %t; log:\n%s", warned, tt.wantWarn, logs)
			}
		})
	}
}

func TestFetchAndRebuildSurvivesPanic(t *testing.T) {
	// Arrange
	inst, web := testInstance(t)
	s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public")}
	if err := s.Rebuild(t.Context()); err != nil {
		t.Fatal(err)
	}
	before := *s.current.Load()
	s.fetch = func(context.Context, instance.Instance, settings.Fetch, func() time.Time) (app.FetchResult, error) {
		panic("boom")
	}
	logger, logged := captureLog()
	s.Log = logger

	// Act
	s.FetchAndRebuild(t.Context())

	// Assert
	if got := *s.current.Load(); got != before {
		t.Errorf("build = %q, want the previous %q", got, before)
	}
	if r := get(t, s.Handler(), "/"); r.StatusCode != http.StatusOK {
		t.Errorf("site status = %d, want 200", r.StatusCode)
	}
	st := s.status
	if st.LastError != "panic: boom" || st.LastFetchOK {
		t.Errorf("status = %+v, want lastError %q and a failed fetch", st, "panic: boom")
	}
	if s.metrics.fetchRuns["error"] != 1 {
		t.Errorf("fetchRuns = %v, want one error", s.metrics.fetchRuns)
	}
	out := logged.String()
	if !strings.Contains(out, `level=ERROR msg="fetch run panicked" panic=boom`) || !strings.Contains(out, "goroutine") {
		t.Errorf("log lacks the error line or the stack: %q", out)
	}

	// The next run starts as usual.
	s.fetch = func(context.Context, instance.Instance, settings.Fetch, func() time.Time) (app.FetchResult, error) {
		return app.FetchResult{}, nil
	}
	s.FetchAndRebuild(t.Context())
	if s.status.LastError != "" {
		t.Errorf("lastError after a good run = %q, want empty", s.status.LastError)
	}
}

//nolint:funlen // accepted: over the size or complexity limit, split when next changed
func TestRunShutsDownCleanlyDuringAFetch(t *testing.T) {
	// Arrange: a source that never answers, and an events.json and source
	// file that must stay as they are.
	inst, web := testInstance(t)
	hang := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer hang.Close()
	srcPath := filepath.Join(inst.SourcesDir(), "hang.json")
	if err := os.MkdirAll(inst.SourcesDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := `{"type":"json","url":"` + hang.URL + `","mapping":{"sourceId":{"path":"id"},"title":{"path":"title"},"start":{"path":"start","format":"2006-01-02 15:04"}}}`
	if err := os.WriteFile(srcPath, []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(inst.CategoryRegistry(), []byte(`{"fallback":"Sonstiges","categories":[{"name":"Sonstiges","icon":["M0 0"]}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	eventsBefore, _ := os.ReadFile(inst.EventsOutput())
	fetchStarted := make(chan struct{})
	var fetchEnded atomic.Bool
	s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public"), Interval: time.Hour,
		FetchSettings: settings.Fetch{AllowPrivateAddresses: true}}
	s.fetch = func(ctx context.Context, i instance.Instance, c settings.Fetch, now func() time.Time) (app.FetchResult, error) {
		close(fetchStarted)
		defer fetchEnded.Store(true)
		return app.Fetch(ctx, httpfetch.New(), i, c, now, nil)
	}
	// An old build that waits for its removal when the shutdown comes.
	if err := s.Rebuild(t.Context()); err != nil {
		t.Fatal(err)
	}
	old := *s.current.Load()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	runDone := make(chan error, 1)
	go func() { runDone <- s.Run(ctx, "127.0.0.1:0") }()
	select {
	case <-fetchStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("the fetch did not start")
	}

	// Act
	started := time.Now()
	cancel()
	var err error
	select {
	case err = <-runDone:
	case <-time.After(shutdownTimeout + 2*time.Second):
		t.Fatal("Run did not return after the shutdown")
	}

	// Assert
	if err != nil {
		t.Errorf("Run = %v, want nil", err)
	}
	if took := time.Since(started); took > shutdownTimeout {
		t.Errorf("shutdown took %s, want at most %s", took, shutdownTimeout)
	}
	if !fetchEnded.Load() {
		t.Error("Run returned while the fetch was still running")
	}
	if got, _ := os.ReadFile(inst.EventsOutput()); !bytes.Equal(got, eventsBefore) {
		t.Errorf("events.json changed:\n%s", got)
	}
	if got, _ := os.ReadFile(srcPath); string(got) != cfg {
		t.Errorf("source file changed:\n%s", got)
	}
	if st := s.Status(); st.LastError != "" {
		t.Errorf("lastError = %q, want none", st.LastError)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("old build still there (stat: %v), want it removed at shutdown", err)
	}
}

func TestHealthzIs503ButLivezStays200OnceShutdownStarts(t *testing.T) {
	// Arrange
	inst, web := testInstance(t)
	s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public"), MetricsAddr: ":0", HealthAddr: "127.0.0.1:0"}
	if err := s.Rebuild(t.Context()); err != nil {
		t.Fatal(err)
	}
	handlers := map[string]http.Handler{"site": s.Handler(), "health listener": s.HealthHandler()}

	for name, h := range handlers {
		// Act
		healthBefore, liveBefore := get(t, h, "/healthz").StatusCode, get(t, h, "/livez")
		liveBody, _ := io.ReadAll(liveBefore.Body)
		s.draining.Store(true)
		healthAfter, liveAfter := get(t, h, "/healthz").StatusCode, get(t, h, "/livez").StatusCode
		s.draining.Store(false)

		// Assert
		if healthBefore != http.StatusOK || liveBefore.StatusCode != http.StatusOK {
			t.Errorf("%s before shutdown: /healthz = %d, /livez = %d, want 200 and 200", name, healthBefore, liveBefore.StatusCode)
		}
		if strings.TrimSpace(string(liveBody)) != `{"alive":true}` {
			t.Errorf("%s /livez body = %s", name, liveBody)
		}
		if healthAfter != http.StatusServiceUnavailable || liveAfter != http.StatusOK {
			t.Errorf("%s after shutdown started: /healthz = %d, /livez = %d, want 503 and 200", name, healthAfter, liveAfter)
		}
	}
	s.draining.Store(true)
	if code := get(t, s.MetricsHandler(), "/healthz").StatusCode; code != http.StatusServiceUnavailable {
		t.Errorf("detailed /healthz while draining = %d, want 503", code)
	}
}

func TestLivezIs200BeforeTheFirstBuild(t *testing.T) {
	inst, web := testInstance(t)
	s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public")}

	live, health := get(t, s.Handler(), "/livez").StatusCode, get(t, s.Handler(), "/healthz").StatusCode

	if live != http.StatusOK || health != http.StatusServiceUnavailable {
		t.Errorf("/livez = %d, /healthz = %d, want 200 and 503", live, health)
	}
}

func TestLivezSwitchesOffWithThePublicHealthz(t *testing.T) {
	inst, web := testInstance(t)
	s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public"), Disable: settings.Endpoints{PublicHealthz: true}}
	if err := s.Rebuild(t.Context()); err != nil {
		t.Fatal(err)
	}

	site, health := get(t, s.Handler(), "/livez").StatusCode, get(t, s.HealthHandler(), "/livez").StatusCode

	if site != http.StatusNotFound || health != http.StatusOK {
		t.Errorf("/livez on the site = %d (want 404), on the health listener = %d (want 200)", site, health)
	}
}

func TestRunMarksTheServerAsDrainingOnShutdown(t *testing.T) {
	inst, web := testInstance(t)
	s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public")}
	listening := make(chan struct{})
	s.listen = func(ctx context.Context, addr string) (net.Listener, error) {
		ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
		if err == nil {
			close(listening)
		}
		return ln, err
	}
	ctx, cancel := context.WithCancel(t.Context())
	runDone := make(chan error, 1)
	go func() { runDone <- s.Run(ctx, "127.0.0.1:0") }()
	select {
	case <-listening:
	case err := <-runDone:
		t.Fatalf("Run = %v, want it to listen", err)
	}
	if s.draining.Load() {
		t.Fatal("draining before the shutdown")
	}

	cancel()
	<-runDone

	if !s.draining.Load() {
		t.Error("draining = false after Run returned, want true")
	}
}

func TestLogProxyAdviceOnlyForListenersOthersCanReach(t *testing.T) {
	tests := []struct {
		name string
		addr string
		want bool
	}{
		{"all interfaces", "[::]:8080", true},
		{"all ipv4 interfaces", "0.0.0.0:8080", true},
		{"lan address", "192.168.1.5:8080", true},
		{"loopback v4", "127.0.0.1:8080", false},
		{"loopback v6", "[::1]:8080", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			logger, logs := captureLog()
			a, err := net.ResolveTCPAddr("tcp", tt.addr)
			if err != nil {
				t.Fatal(err)
			}

			// Act
			(&Server{Log: logger}).logProxyAdvice(a)

			// Assert
			if got := strings.Contains(logs.String(), "reverse proxy"); got != tt.want {
				t.Errorf("advice logged = %t, want %t; log:\n%s", got, tt.want, logs)
			}
		})
	}
}

func TestPublicServerUsesTheConfiguredLimits(t *testing.T) {
	// Arrange
	s := &Server{Limits: settings.ServeLimits{
		HeaderTimeout: 3 * time.Second, BodyTimeout: 4 * time.Second, IdleTimeout: 5 * time.Second,
		StallTimeout: 6 * time.Second, CrowdedStallTimeout: 2 * time.Second, MinRateGrace: 7 * time.Second,
		MinRate: 100, MaxHeaderBytes: 2048,
	}, LogClientIP: settings.LogClientIPOff}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	// Act
	srv, _ := s.publicServer(ln)

	// Assert
	if srv.ReadHeaderTimeout != 3*time.Second || srv.IdleTimeout != 5*time.Second || srv.MaxHeaderBytes != 2048 {
		t.Errorf("server limits = %v %v %d", srv.ReadHeaderTimeout, srv.IdleTimeout, srv.MaxHeaderBytes)
	}
	if got := s.conns.Load().logIP; got != settings.LogClientIPOff {
		t.Errorf("limiter logIP = %q, want off", got)
	}
}

func TestLimitsFromKeepsEveryField(t *testing.T) {
	// Arrange
	want := serverLimits{header: 1, body: 2, idle: 3, stall: 4, crowdedStall: 5, grace: 6, minRate: 7, headerBytes: 8}

	// Act
	got := limitsFrom(settings.ServeLimits{
		HeaderTimeout: 1, BodyTimeout: 2, IdleTimeout: 3, StallTimeout: 4, CrowdedStallTimeout: 5,
		MinRateGrace: 6, MinRate: 7, MaxHeaderBytes: 8,
	})

	// Assert
	if got != want {
		t.Errorf("limitsFrom = %+v, want %+v", got, want)
	}
}

func TestDefaultLimitsAreTheDocumentedOnes(t *testing.T) {
	// Assert
	if got := limitsFrom(settings.Settings{}.Serve()); got != (serverLimits{}) {
		t.Errorf("zero settings = %+v, want zero (the server then uses the defaults)", got)
	}
	d := defaultServerLimits
	if d.header != 10*time.Second || d.body != 10*time.Second || d.idle != 3*time.Minute || d.stall != 30*time.Second ||
		d.crowdedStall != 5*time.Second || d.grace != time.Minute || d.minRate != 8<<10 || d.headerBytes != 64<<10 {
		t.Errorf("defaults changed: %+v", d)
	}
}
