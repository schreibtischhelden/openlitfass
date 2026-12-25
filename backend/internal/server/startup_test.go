package server

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openlitfass/backend/internal/app"
	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/settings"
	"openlitfass/backend/internal/site"
)

// gate holds a build at its last step (policiesOf) until it is opened, in
// the place of slow storage.
type gate struct {
	reached chan struct{}
	open    chan struct{}
}

func holdBuild(s *Server) gate {
	g := gate{reached: make(chan struct{}, 1), open: make(chan struct{})}
	s.policiesOf = func(inst instance.Instance, webDir, out string) (site.Policies, error) {
		g.reached <- struct{}{}
		<-g.open
		return site.PoliciesOf(inst, webDir, out)
	}
	return g
}

func (g gate) await(t *testing.T) {
	t.Helper()
	select {
	case <-g.reached:
	case <-time.After(5 * time.Second):
		t.Fatal("no build started")
	}
}

// runUntilBuilding runs s and returns once its first build is held, with the
// site's and the health listener's address.
func runUntilBuilding(t *testing.T, s *Server) (r *running, g gate) {
	t.Helper()
	g = holdBuild(s)
	r = &running{s: s, done: make(chan error, 1), log: &lockedBuffer{}}
	s.Log = loggerTo(r.log)
	addrs := make(chan string, 2)
	s.listen = func(ctx context.Context, addr string) (ln net.Listener, err error) {
		if ln, err = listenTCP(ctx, addr); err == nil {
			addrs <- ln.Addr().String()
		}
		return ln, err
	}
	ctx, cancel := context.WithCancel(t.Context())
	r.stop = cancel
	t.Cleanup(cancel)
	go func() { r.done <- s.Run(ctx, "127.0.0.1:0") }()
	g.await(t)
	r.site, r.health = <-addrs, <-addrs
	return r, g
}

func TestThePortsAnswerDuringTheFirstBuild(t *testing.T) {
	// Arrange
	inst, web := testInstance(t)
	s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public"), HealthAddr: "127.0.0.1:0"}

	// Act
	r, g := runUntilBuilding(t, s)

	// Assert: alive, not ready, and nothing of the unfinished build.
	wantStatus(t, "during the first build", map[[2]string]int{
		{r.site, "/livez"}: 200, {r.site, "/healthz"}: 503, {r.site, "/"}: 503, {r.site, "/index.html"}: 503,
		{r.health, "/livez"}: 200, {r.health, "/healthz"}: 503,
	})
	close(g.open)
	r.stop()
	if err := r.wait(t); err != nil {
		t.Errorf("Run = %v, want nil", err)
	}
}

func TestASignalInterruptsTheFirstBuild(t *testing.T) {
	// Arrange: a shutdown delay, which has nothing to keep serving here.
	inst, web := testInstance(t)
	s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public"), HealthAddr: "127.0.0.1:0", ShutdownDelay: time.Minute}
	r, g := runUntilBuilding(t, s)

	// Act
	r.stop()
	close(g.open)
	err := r.wait(t)

	// Assert
	if err != nil {
		t.Errorf("Run = %v, want nil", err)
	}
	if s.current.Load() != nil {
		t.Error("the interrupted build went live")
	}
	if got := s.metrics.builds["failed"]; got != 0 {
		t.Errorf("failed builds = %d, want none", got)
	}
	log := r.log.String()
	assertInOrder(t, log, "shutting down", "shutdown complete")
	if !strings.Contains(log, "first build interrupted by shutdown") || strings.Contains(log, "level=ERROR") {
		t.Errorf("log:\n%s", log)
	}
}

func TestASignalInterruptsARebuild(t *testing.T) {
	// Arrange: a live build and a fetch that asks for the next one.
	inst, web := testInstance(t)
	s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public"), Interval: time.Hour}
	s.fetch = func(context.Context, instance.Instance, settings.Fetch, func() time.Time) (app.FetchResult, error) {
		return app.FetchResult{Written: true}, nil
	}
	if err := s.Rebuild(t.Context()); err != nil {
		t.Fatal(err)
	}
	g := holdBuild(s)
	// The first build of Run passes, the one after the fetch is held.
	held := s.policiesOf
	builds := 0
	s.policiesOf = func(i instance.Instance, webDir, out string) (site.Policies, error) {
		if builds++; builds == 1 {
			return site.PoliciesOf(i, webDir, out)
		}
		return held(i, webDir, out)
	}
	log := &lockedBuffer{}
	s.Log = loggerTo(log)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx, "127.0.0.1:0") }()
	g.await(t)
	live := *s.current.Load()

	// Act
	cancel()
	close(g.open)
	var err error
	select {
	case err = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return")
	}

	// Assert
	if err != nil {
		t.Errorf("Run = %v, want nil", err)
	}
	if got := *s.current.Load(); got != live {
		t.Errorf("live build = %s, want still %s", got, live)
	}
	if st := s.Status(); st.LastError != "" {
		t.Errorf("lastError = %q, want none", st.LastError)
	}
	if !strings.Contains(log.String(), "rebuild interrupted by shutdown") || strings.Contains(log.String(), "level=ERROR") {
		t.Errorf("log:\n%s", log.String())
	}
}

func TestRebuildStopsWhenCancelled(t *testing.T) {
	// Arrange: cancelled once site.Build has started.
	inst, web := testInstance(t)
	s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public")}
	ctx, cancel := context.WithCancel(t.Context())
	s.Now = func() time.Time {
		cancel()
		return time.Now()
	}

	// Act
	err := s.Rebuild(ctx)

	// Assert: nothing live; the unfinished build stays for a later cleanup.
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Rebuild = %v, want %v", err, context.Canceled)
	}
	if s.current.Load() != nil {
		t.Error("the cancelled build went live")
	}
	left, _ := filepath.Glob(filepath.Join(s.PublicDir, "build-*", site.BuildMarker))
	if len(left) != 1 {
		t.Errorf("unfinished builds left = %v, want one", left)
	}
}

func TestACancelledRemovalKeepsTheBuildMarker(t *testing.T) {
	// Arrange
	dir := filepath.Join(t.TempDir(), "build-1")
	for _, f := range []string{site.BuildMarker, "index.html", "js/app.js"} {
		p := filepath.Join(dir, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()

	// Act
	removeBuild(cancelled, dir, loggerTo(&lockedBuffer{}))
	_, markerErr := os.Stat(filepath.Join(dir, site.BuildMarker))
	removeBuild(t.Context(), dir, loggerTo(&lockedBuffer{}))
	_, dirErr := os.Stat(dir)

	// Assert
	if markerErr != nil {
		t.Errorf("marker gone after the cancelled removal: %v", markerErr)
	}
	if !errors.Is(dirErr, os.ErrNotExist) {
		t.Errorf("directory still there: %v", dirErr)
	}
}
