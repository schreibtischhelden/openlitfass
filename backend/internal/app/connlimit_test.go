package app

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func listenLocal(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return ln
}

func dial(t *testing.T, ln net.Listener) net.Conn {
	t.Helper()
	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

// request sends one GET on c and returns the status of the answer; the
// connection stays open.
func request(c net.Conn, path string, wait time.Duration) (int, error) {
	if _, err := fmt.Fprintf(c, "GET %s HTTP/1.1\r\nHost: test\r\n\r\n", path); err != nil {
		return 0, err
	}
	_ = c.SetReadDeadline(time.Now().Add(wait))
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		return 0, err
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	return resp.StatusCode, nil
}

// closedByServer reports whether the server closed c.
func closedByServer(c net.Conn) bool {
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, err := c.Read(make([]byte, 1))
	return errors.Is(err, io.EOF)
}

func TestConnLimiterClosesTheLongestIdleConnectionAtTheLimit(t *testing.T) {
	// Arrange: room for three connections.
	limiter := newConnLimiter(3)
	ln := listenLocal(t)
	srv := &http.Server{
		Handler:           http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "ok") }),
		ReadHeaderTimeout: 10 * time.Second,
		ConnState:         limiter.track,
	}
	go func() { _ = srv.Serve(limiter.listener(ln)) }()
	t.Cleanup(func() { _ = srv.Close() })

	// Act: three visitors keep their connection after one request, a
	// fourth arrives.
	first, second, third := dial(t, ln), dial(t, ln), dial(t, ln)
	for i, c := range []net.Conn{first, second, third} {
		if code, err := request(c, "/", 5*time.Second); err != nil || code != http.StatusOK {
			t.Fatalf("visitor %d: status %d, err %v", i+1, code, err)
		}
		// The server reports a connection idle only after the client has
		// its response; without waiting, the idle order can differ from
		// the order of the requests.
		waitFor(t, fmt.Sprintf("visitor %d to be idle", i+1), func() bool { return idleOrClosed(limiter) == i+1 })
	}
	fourth := dial(t, ln)
	code, err := request(fourth, "/", 5*time.Second)

	// Assert: the fourth is served; the two connections that were idle the
	// longest had to go, the third is still usable.
	if err != nil || code != http.StatusOK {
		t.Fatalf("fourth visitor: status %d, err %v", code, err)
	}
	if !closedByServer(first) || !closedByServer(second) {
		t.Errorf("the two longest idle connections should be closed")
	}
	if code, err := request(third, "/", 5*time.Second); err != nil || code != http.StatusOK {
		t.Errorf("third visitor's connection: status %d, err %v", code, err)
	}
	if _, closedIdle := limiter.stats(); closedIdle != 2 {
		t.Errorf("closed %d idle connections, want 2", closedIdle)
	}
}

func TestConnLimiterAsksClientsToCloseWhileCrowded(t *testing.T) {
	// Arrange: room for two connections, one of them kept for new clients.
	limiter := newConnLimiter(2)
	ln := listenLocal(t)
	srv := &http.Server{
		Handler:           limiter.handler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "ok") })),
		ReadHeaderTimeout: 10 * time.Second,
		ConnState:         limiter.track,
	}
	go func() { _ = srv.Serve(limiter.listener(ln)) }()
	t.Cleanup(func() { _ = srv.Close() })
	client := &http.Client{Transport: &http.Transport{}}

	// Act: one visitor alone, then a second one while a connection that is
	// stuck in its request holds the other slot.
	alone, err := client.Get("http://" + ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	_ = alone.Body.Close()
	client.CloseIdleConnections()
	waitFor(t, "no open connection", func() bool { open, _ := limiter.stats(); return open == 0 })
	stuck := dial(t, ln)
	if _, err := fmt.Fprint(stuck, "GET / HTTP/1.1\r\n"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the stuck connection", func() bool { open, _ := limiter.stats(); return open == 1 })
	crowded, err := client.Get("http://" + ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	_ = crowded.Body.Close()

	// Assert
	if alone.Close {
		t.Errorf("a visitor alone should keep the connection")
	}
	if !crowded.Close {
		t.Errorf("a visitor in the last free slot should be asked to close the connection")
	}
}

func TestServerHoldsNoMoreThanMaxConnectionsAndKeepsMetricsReachable(t *testing.T) {
	// Arrange: a site with room for two connections and a metrics
	// listener.
	inst, web := testInstance(t)
	s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public"), MaxConnections: 2}
	if err := s.Rebuild(); err != nil {
		t.Fatal(err)
	}
	ln := listenLocal(t)
	srv, limited := s.publicServer(ln)
	go func() { _ = srv.Serve(limited) }()
	t.Cleanup(func() { _ = srv.Close() })
	metricsLn := listenLocal(t)
	metricsSrv := &http.Server{Handler: s.MetricsHandler(), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = metricsSrv.Serve(metricsLn) }()
	t.Cleanup(func() { _ = metricsSrv.Close() })

	// Act: two clients start a request and never finish it, a visitor
	// arrives.
	stuck := []net.Conn{dial(t, ln), dial(t, ln)}
	for _, c := range stuck {
		if _, err := fmt.Fprint(c, "GET / HTTP/1.1\r\n"); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, "two open connections", func() bool { open, _ := s.conns.Load().stats(); return open == 2 })
	visitor := dial(t, ln)
	_, errWhileFull := request(visitor, "/healthz", 300*time.Millisecond)
	metricsCode, metricsErr := request(dial(t, metricsLn), "/healthz", 5*time.Second)
	var metrics strings.Builder
	s.WriteMetrics(&metrics)

	// Assert: the visitor waits, the metrics listener answers and shows
	// the full house.
	if !errors.Is(errWhileFull, os.ErrDeadlineExceeded) {
		t.Errorf("visitor at the limit: err %v, want no answer yet", errWhileFull)
	}
	if metricsErr != nil || metricsCode != http.StatusOK {
		t.Errorf("metrics listener at the limit: status %d, err %v", metricsCode, metricsErr)
	}
	for _, want := range []string{"openlitfass_http_connections 2\n", "openlitfass_http_connections_limit 2\n"} {
		if !strings.Contains(metrics.String(), want) {
			t.Errorf("metrics lack %q", want)
		}
	}

	// Act: one of the stuck clients gives up.
	_ = stuck[0].Close()
	_ = visitor.SetReadDeadline(time.Now().Add(5 * time.Second))
	resp, err := http.ReadResponse(bufio.NewReader(visitor), nil)

	// Assert: the waiting visitor gets the answer to the request it sent.
	if err != nil {
		t.Fatalf("visitor after a connection was freed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("visitor after a connection was freed: status %d", resp.StatusCode)
	}
}

// idleOrClosed counts the connections the limiter has seen go idle: those
// still idle and those it closed to make room.
func idleOrClosed(l *connLimiter) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.idle.Len() + int(l.closedIdle)
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}
