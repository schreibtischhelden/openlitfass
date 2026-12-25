package server

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"openlitfass/backend/internal/app"
	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/settings"
	"openlitfass/backend/internal/sources"
)

func listenTCP(ctx context.Context, addr string) (net.Listener, error) {
	var lc net.ListenConfig
	return lc.Listen(ctx, "tcp", addr)
}

// running is a Server whose Run is going, with real listeners on loopback
// and a shutdown delay the test ends itself.
type running struct {
	s                     *Server
	log                   *lockedBuffer
	stop                  context.CancelFunc
	done                  chan error
	delay                 chan time.Duration // receives the delay Run waits for
	endDelay              chan time.Time
	site, health, metrics string // addresses; empty if not opened
}

// buildTimeout only ends a hung test: a build of the 16 MB events file takes
// more than 5 s with -race on a loaded machine.
const buildTimeout = time.Minute

// start runs s and returns once it listens and its first build is over; a
// listen of its own still has its addresses recorded.
func start(t *testing.T, s *Server) *running {
	t.Helper()
	r := &running{s: s, done: make(chan error, 1), delay: make(chan time.Duration, 1), endDelay: make(chan time.Time)}
	addrs := make(chan string, 3)
	listen := s.listen
	if listen == nil {
		listen = listenTCP
	}
	s.listen = func(ctx context.Context, addr string) (net.Listener, error) {
		ln, err := listen(ctx, addr)
		if err == nil {
			addrs <- ln.Addr().String()
		}
		return ln, err
	}
	s.after = func(d time.Duration) <-chan time.Time {
		r.delay <- d
		return r.endDelay
	}
	r.log = &lockedBuffer{}
	built := make(chan struct{})
	s.afterFirstBuild = func() { close(built) }
	s.Log = loggerTo(r.log)
	ctx, cancel := context.WithCancel(t.Context())
	r.stop = cancel
	t.Cleanup(cancel)
	go func() { r.done <- s.Run(ctx, "127.0.0.1:0") }()
	targets := []*string{&r.site}
	if s.HealthAddr != "" {
		targets = append(targets, &r.health)
	}
	if s.metricsListenerOn() {
		targets = append(targets, &r.metrics)
	}
	for _, p := range targets {
		select {
		case *p = <-addrs:
		case <-time.After(5 * time.Second):
			t.Fatal("listeners not opened")
		}
	}
	select {
	case <-built:
	case <-time.After(buildTimeout):
		t.Fatal("first build not finished")
	}
	return r
}

func (r *running) wait(t *testing.T) error {
	t.Helper()
	select {
	case err := <-r.done:
		return err
	case <-time.After(shutdownTimeout + 2*time.Second):
		t.Fatal("Run did not return")
		return nil
	}
}

func (r *running) awaitDelay(t *testing.T) time.Duration {
	t.Helper()
	select {
	case d := <-r.delay:
		return d
	case <-time.After(5 * time.Second):
		t.Fatal("no shutdown delay")
		return 0
	}
}

// statusOf asks for url on a new connection; 0 if it is refused.
func statusOf(t *testing.T, addr, path string) int {
	t.Helper()
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+addr+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := client.Do(req)
	if err != nil {
		return 0
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, res.Body)
	return res.StatusCode
}

func wantStatus(t *testing.T, phase string, want map[[2]string]int) {
	t.Helper()
	for target, code := range want {
		if got := statusOf(t, target[0], target[1]); got != code {
			t.Errorf("%s: %s%s = %d, want %d (0: refused)", phase, target[0], target[1], got, code)
		}
	}
}

// startDownload requests path and reads only the headers, so the request
// stays in flight until the returned body is read.
func startDownload(t *testing.T, addr, path string) *http.Response {
	t.Helper()
	var d net.Dialer
	c, err := d.DialContext(t.Context(), "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	if err := c.(*net.TCPConn).SetReadBuffer(64 << 10); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(c, "GET "+path+" HTTP/1.1\r\nHost: "+addr+"\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	res, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("%s = %d, want 200", path, res.StatusCode)
	}
	return res
}

func TestShutdownServes503WhileTheSiteStillServes(t *testing.T) {
	// Arrange: all three listeners, an old build waiting for its removal and
	// a download too large for the socket buffers.
	inst, web := testInstance(t)
	events := `{"events":[]}` + strings.Repeat(" ", 16<<20)
	if err := os.WriteFile(filepath.Join(inst.Dir, "data", "events.json"), []byte(events), 0o644); err != nil {
		t.Fatal(err)
	}
	r := start(t, &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public"),
		HealthAddr: "127.0.0.1:0", MetricsAddr: "127.0.0.1:0", ShutdownDelay: 10 * time.Second})
	old := *r.s.current.Load()
	if err := r.s.Rebuild(t.Context()); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, "before", map[[2]string]int{
		{r.site, "/healthz"}: 200, {r.health, "/healthz"}: 200, {r.metrics, "/healthz"}: 200,
	})
	download := startDownload(t, r.site, "/data/events.json")

	// Act: the signal.
	r.stop()
	delay := r.awaitDelay(t)

	// Assert: new connections are served, /healthz says 503.
	if delay != 10*time.Second {
		t.Errorf("delay = %s, want 10s", delay)
	}
	wantStatus(t, "during the delay", map[[2]string]int{
		{r.site, "/"}: 200, {r.site, "/healthz"}: 503, {r.site, "/livez"}: 200,
		{r.health, "/healthz"}: 503, {r.health, "/livez"}: 200, {r.metrics, "/healthz"}: 503,
	})
	if _, err := os.Stat(old); err != nil {
		t.Errorf("old build removed while the site still serves: %v", err)
	}

	// Act: the delay ends.
	r.endDelay <- time.Now()
	deadline := time.Now().Add(5 * time.Second)
	for statusOf(t, r.site, "/livez") != 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}

	// Assert: the site is closed, the health listeners are not.
	wantStatus(t, "during the drain", map[[2]string]int{
		{r.site, "/"}: 0, {r.health, "/healthz"}: 503, {r.health, "/livez"}: 200, {r.metrics, "/healthz"}: 503,
	})
	select {
	case err := <-r.done:
		t.Fatalf("Run returned with a request in flight: %v", err)
	default:
	}

	// Act: the open request finishes.
	n, err := io.Copy(io.Discard, download.Body)

	// Assert: it got everything, Run ends and nothing listens any more.
	if err != nil || n != int64(len(events)) {
		t.Errorf("download in flight: %d of %d bytes, err %v", n, len(events), err)
	}
	if err := r.wait(t); err != nil {
		t.Errorf("Run = %v, want nil", err)
	}
	wantStatus(t, "after", map[[2]string]int{
		{r.site, "/"}: 0, {r.health, "/healthz"}: 0, {r.metrics, "/healthz"}: 0,
	})
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("old build still there (stat: %v)", err)
	}
	assertInOrder(t, r.log.String(), "shutting down", "shutdown delay", "closing the site", "closing the health and metrics", "shutdown complete")
}

func assertInOrder(t *testing.T, log string, parts ...string) {
	t.Helper()
	rest := log
	for _, p := range parts {
		_, after, ok := strings.Cut(rest, p)
		if !ok {
			t.Errorf("log lacks %q, or not in this order:\n%s", p, log)
			return
		}
		rest = after
	}
}

func TestShutdownWithoutAHealthListener(t *testing.T) {
	// Arrange
	inst, web := testInstance(t)
	r := start(t, &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public"), ShutdownDelay: time.Second})

	// Act
	r.stop()
	r.awaitDelay(t)

	// Assert: the site's own /healthz says 503 until the site closes.
	wantStatus(t, "during the delay", map[[2]string]int{{r.site, "/healthz"}: 503, {r.site, "/"}: 200})
	r.endDelay <- time.Now()
	if err := r.wait(t); err != nil {
		t.Errorf("Run = %v, want nil", err)
	}
	wantStatus(t, "after", map[[2]string]int{{r.site, "/healthz"}: 0})
}

func TestShutdownWithoutADelayDoesNotWait(t *testing.T) {
	inst, web := testInstance(t)
	r := start(t, &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public")})

	r.stop()

	if err := r.wait(t); err != nil {
		t.Errorf("Run = %v, want nil", err)
	}
	if len(r.delay) != 0 || strings.Contains(r.log.String(), "shutdown delay,") {
		t.Errorf("waited although no delay is set:\n%s", r.log.String())
	}
}

func TestNoFetchRunStartsAfterTheSignal(t *testing.T) {
	// Arrange: a fetch loop that runs all the time.
	inst, web := testInstance(t)
	var runs atomic.Int32
	s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public"), Interval: time.Millisecond, ShutdownDelay: time.Second}
	s.fetch = func(ctx context.Context, _ instance.Instance, _ settings.Fetch, _ func() time.Time) (app.FetchResult, error) {
		runs.Add(1)
		if ctx.Err() != nil {
			return app.FetchResult{}, sources.ErrShutdown
		}
		return app.FetchResult{}, nil
	}
	r := start(t, s)
	deadline := time.Now().Add(5 * time.Second)
	for runs.Load() < 3 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}

	// Act: a run that was going at the signal may still end.
	r.stop()
	r.awaitDelay(t)
	time.Sleep(20 * time.Millisecond)
	before := runs.Load()
	time.Sleep(30 * time.Millisecond)

	// Assert
	if after := runs.Load(); before < 3 || after != before {
		t.Errorf("fetch runs during the delay: %d, then %d", before, after)
	}
	if next := s.Status().NextFetch; next != nil {
		t.Errorf("nextFetch = %s during the shutdown, want none", next)
	}
	r.endDelay <- time.Now()
	if err := r.wait(t); err != nil {
		t.Errorf("Run = %v, want nil", err)
	}
}

// failingListener accepts nothing and fails once fail is closed.
type failingListener struct {
	net.Listener
	fail chan struct{}
}

var errBroken = errors.New("broken listener")

func (l failingListener) Accept() (net.Conn, error) {
	<-l.fail
	return nil, errBroken
}

func TestAFailingListenerEndsRunWithoutADelay(t *testing.T) {
	// Arrange: the health listener (the second one) breaks.
	inst, web := testInstance(t)
	fail := make(chan struct{})
	var opened atomic.Int32
	s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public"), HealthAddr: "127.0.0.1:0", ShutdownDelay: time.Minute}
	s.listen = func(ctx context.Context, addr string) (net.Listener, error) {
		ln, err := listenTCP(ctx, addr)
		if err != nil {
			return nil, err
		}
		if opened.Add(1) == 2 {
			return failingListener{ln, fail}, nil
		}
		return ln, nil
	}
	r := start(t, s)

	// Act
	close(fail)

	// Assert
	if err := r.wait(t); !errors.Is(err, errBroken) {
		t.Errorf("Run = %v, want %v", err, errBroken)
	}
	if len(r.delay) != 0 {
		t.Error("waited for the delay after a listener error")
	}
}

func TestAListenErrorClosesTheOpenListeners(t *testing.T) {
	// Arrange: the third listener cannot be opened.
	inst, web := testInstance(t)
	var open []string
	s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public"), HealthAddr: "127.0.0.1:0", MetricsAddr: "nowhere:-1"}
	s.listen = func(ctx context.Context, addr string) (net.Listener, error) {
		ln, err := listenTCP(ctx, addr)
		if err == nil {
			open = append(open, ln.Addr().String())
		}
		return ln, err
	}

	// Act
	err := s.Run(t.Context(), "127.0.0.1:0")

	// Assert
	if err == nil || !strings.Contains(err.Error(), "listen on nowhere:-1") {
		t.Fatalf("Run = %v, want the listen error", err)
	}
	for _, addr := range open {
		if code := statusOf(t, addr, "/healthz"); code != 0 {
			t.Errorf("%s still answers with %d", addr, code)
		}
	}
}
