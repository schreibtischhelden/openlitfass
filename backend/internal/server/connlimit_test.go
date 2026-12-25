package server

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"openlitfass/backend/internal/settings"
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
	limiter := newConnLimiter(3, 0)
	limiter.minIdle = 50 * time.Millisecond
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
		waitFor(t, limiter, fmt.Sprintf("visitor %d to be idle", i+1), func() bool { return idleOrClosed(limiter) == i+1 })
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
	if _, closedIdle, _ := limiter.stats(); closedIdle != 2 {
		t.Errorf("closed %d idle connections, want 2", closedIdle)
	}
}

func TestConnLimiterAsksClientsToCloseWhileCrowded(t *testing.T) {
	// Arrange: room for two connections, one of them kept for new clients.
	limiter := newConnLimiter(2, 0)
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
	waitFor(t, limiter, "no open connection", func() bool { open, _, _ := limiter.stats(); return open == 0 })
	stuck := dial(t, ln)
	if _, err := fmt.Fprint(stuck, "GET / HTTP/1.1\r\n"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, limiter, "the stuck connection", func() bool { open, _, _ := limiter.stats(); return open == 1 })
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
	if err := s.Rebuild(t.Context()); err != nil {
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
	waitFor(t, s.conns.Load(), "two open connections", func() bool { open, _, _ := s.conns.Load().stats(); return open == 2 })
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

// waitFor blocks until ok reports true, re-checking each time l says its
// counts may have changed. It fails the test if nothing happens for a
// long time.
func waitFor(t *testing.T, l *connLimiter, what string, ok func() bool) {
	t.Helper()
	for !ok() {
		select {
		case <-l.changed:
		case <-time.After(5 * time.Second):
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

// serveLimited serves "ok" through limiter on a local listener whose
// header timeout outlasts every test.
func serveLimited(t *testing.T, limiter *connLimiter) net.Listener {
	t.Helper()
	ln := listenLocal(t)
	srv := &http.Server{
		Handler:           limiter.handler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "ok") })),
		ReadHeaderTimeout: time.Minute,
		ConnState:         limiter.track,
	}
	go func() { _ = srv.Serve(limiter.listener(ln)) }()
	t.Cleanup(func() { _ = srv.Close() })
	return ln
}

// dialFrom connects to ln from the loopback address from, so a test can
// play several clients. Linux answers on all of 127.0.0.0/8; elsewhere the
// test is skipped.
func dialFrom(t *testing.T, ln net.Listener, from string) net.Conn {
	t.Helper()
	d := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP(from)}}
	c, err := d.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Skipf("cannot connect from %s: %v", from, err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func TestOneAddressCannotKeepVisitorsInTheAcceptQueue(t *testing.T) {
	// Arrange: room for eight connections, two per address while crowded;
	// loopback counts as public here.
	limiter := newConnLimiter(8, 2)
	limiter.exempt = func(netip.Addr) bool { return false }
	ln := serveLimited(t, limiter)

	// Act: one address opens twenty connections and never finishes a
	// request, then one more that waits for an answer; a visitor from
	// another address arrives.
	for range 20 {
		if _, err := fmt.Fprint(dialFrom(t, ln, "127.0.0.2"), "GET / HTTP/1.1\r\n"); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, limiter, "the attacker's connections to be held or refused", func() bool {
		open, _, refused := limiter.stats()
		return open == 7 && refused == 13
	})
	extra := dialFrom(t, ln, "127.0.0.2")
	_ = extra.SetReadDeadline(time.Now().Add(5 * time.Second))
	refusedResp, refusedErr := http.ReadResponse(bufio.NewReader(extra), nil)
	visitorCode, visitorErr := request(dialFrom(t, ln, "127.0.0.1"), "/", 3*time.Second)

	// Assert: the attacker holds no more than the slots it had before the
	// listener was crowded, its further connections are told so at once,
	// and the visitor is served.
	if refusedErr != nil || refusedResp.StatusCode != http.StatusServiceUnavailable || refusedResp.Header.Get("Retry-After") == "" {
		t.Errorf("connection over the limit: %v, err %v, want 503 with Retry-After", refusedResp, refusedErr)
	} else {
		body, _ := io.ReadAll(refusedResp.Body)
		if string(body) != http.StatusText(http.StatusServiceUnavailable)+"\n" {
			t.Errorf("refusal body %q", body)
		}
	}
	if visitorErr != nil || visitorCode != http.StatusOK {
		t.Errorf("visitor: status %d, err %v, want 200", visitorCode, visitorErr)
	}
}

func TestPerClientLimitWaitsUntilTheListenerIsCrowded(t *testing.T) {
	// Arrange: room for sixteen connections, two per address while
	// crowded; loopback counts as public here.
	limiter := newConnLimiter(16, 2)
	limiter.exempt = func(netip.Addr) bool { return false }
	ln := serveLimited(t, limiter)

	// Act: one address, as a few people behind one NAT router, keeps five
	// connections and uses each.
	var codes []int
	for range 5 {
		code, err := request(dialFrom(t, ln, "127.0.0.2"), "/", 3*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		codes = append(codes, code)
	}

	// Assert
	for i, code := range codes {
		if code != http.StatusOK {
			t.Errorf("connection %d: status %d, want 200", i+1, code)
		}
	}
	if _, _, refused := limiter.stats(); refused != 0 {
		t.Errorf("refused %d connections of a listener that is not crowded", refused)
	}
}

func TestReverseProxiesAndContainerNetworksAreExemptFromThePerClientLimit(t *testing.T) {
	// Arrange
	cases := map[string]bool{
		"127.0.0.1": true, "::1": true, "10.1.2.3": true, "172.18.0.5": true, "192.168.1.10": true,
		"fd00::1": true, "fe80::1": true, "169.254.1.1": true,
		"203.0.113.7": false, "2001:db8::1": false, "8.8.8.8": false,
	}
	for addr, want := range cases {
		// Act
		got := notPublic(netip.MustParseAddr(addr))

		// Assert
		if got != want {
			t.Errorf("notPublic(%s) = %t, want %t", addr, got, want)
		}
	}
}

//nolint:gocognit // accepted: over the size or complexity limit, split when next changed
func TestSaturatingKeepAliveClientsLoseNoRequests(t *testing.T) {
	// Arrange: room for sixteen connections.
	limiter := newConnLimiter(16, 0)
	ln := serveLimited(t, limiter)

	// Act: forty clients send request after request on their keep-alive
	// connection, opening a new one when asked to close.
	var ok, lost atomic.Int64
	end := time.Now().Add(2 * time.Second)
	var wg sync.WaitGroup
	for range 40 {
		wg.Go(func() {
			var c net.Conn
			var br *bufio.Reader
			drop := func() { _ = c.Close(); c = nil }
			for time.Now().Before(end) {
				if c == nil {
					var err error
					if c, err = net.Dial("tcp", ln.Addr().String()); err != nil {
						continue
					}
					br = bufio.NewReader(c)
				}
				_ = c.SetDeadline(time.Now().Add(5 * time.Second))
				if _, err := fmt.Fprint(c, "GET / HTTP/1.1\r\nHost: test\r\n\r\n"); err != nil {
					lost.Add(1)
					drop()
					continue
				}
				resp, err := http.ReadResponse(br, nil)
				if err != nil {
					lost.Add(1)
					drop()
					continue
				}
				_, _ = io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
				ok.Add(1)
				if resp.Close {
					drop()
				}
			}
			if c != nil {
				drop()
			}
		})
	}
	wg.Wait()

	// Assert: no request went into a connection the server was closing.
	if ok.Load() == 0 || lost.Load() != 0 {
		t.Errorf("%d requests answered, %d lost", ok.Load(), lost.Load())
	}
}

func TestPrivateNetworkIsExemptFromThePerClientLimit(t *testing.T) {
	// Arrange: room for eight connections, two per address while crowded,
	// with the default exemptions; loopback stands in for a reverse proxy.
	limiter := newConnLimiter(8, 2)
	ln := serveLimited(t, limiter)

	// Act: the proxy's address holds every slot with requests that never
	// finish, and more of its connections wait.
	for range 12 {
		if _, err := fmt.Fprint(dialFrom(t, ln, "127.0.0.2"), "GET / HTTP/1.1\r\n"); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, limiter, "every slot to be taken", func() bool { open, _, _ := limiter.stats(); return open == 8 })
	// Accept takes no further connection while eight are open, so nothing
	// is left that could still be turned away.

	// Assert: nothing was turned away; the rest waits for a slot as
	// before the limit existed.
	if open, _, refused := limiter.stats(); open != 8 || refused != 0 {
		t.Errorf("open %d, refused %d; want 8 open and none refused", open, refused)
	}
}

func TestTurnedAwayConnectionsAreLoggedAtMostOncePerInterval(t *testing.T) {
	// Arrange
	logger, logged := captureLog()
	limiter := newConnLimiter(8, 2)
	limiter.logIP = settings.LogClientIPFull
	limiter.log = logger
	addr := netip.MustParseAddr("203.0.113.7")

	// Act: three refusals in quick succession.
	for range 3 {
		limiter.mu.Lock()
		limiter.refused++
		limiter.unlogged++
		limiter.mu.Unlock()
		limiter.logRefusal(addr)
	}

	// Assert: one line that names the address and the way out.
	out := logged.String()
	if n := strings.Count(out, "connection limit:"); n != 1 {
		t.Fatalf("%d log lines, want 1:\n%s", n, out)
	}
	for _, want := range []string{"refused=1 ", "latest_client=203.0.113.7", `level=WARN msg="connection limit:`, "maxConnectionsPerClient to 0"} {
		if !strings.Contains(out, want) {
			t.Errorf("log lacks %q:\n%s", want, out)
		}
	}
}

func TestClientForLog(t *testing.T) {
	tests := []struct {
		name, addr, mode, want string
	}{
		{"ipv4 truncated by default", "203.0.113.77", "", "203.0.113.0/24"},
		{"ipv4 truncated", "203.0.113.77", settings.LogClientIPTruncated, "203.0.113.0/24"},
		{"ipv6 truncated", "2001:db8:1234:5678:9abc:def0:1234:5678", settings.LogClientIPTruncated, "2001:db8:1234::/48"},
		{"ipv4 in ipv6 is truncated as ipv4", "::ffff:203.0.113.77", settings.LogClientIPTruncated, "203.0.113.0/24"},
		{"full ipv4", "203.0.113.77", settings.LogClientIPFull, "203.0.113.77"},
		{"full ipv6", "2001:db8::1", settings.LogClientIPFull, "2001:db8::1"},
		{"off", "203.0.113.77", settings.LogClientIPOff, ""},
		{"unknown mode counts as truncated", "203.0.113.77", "bogus", "203.0.113.0/24"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			got := clientForLog(netip.MustParseAddr(tt.addr), tt.mode)

			// Assert
			if got != tt.want {
				t.Errorf("clientForLog(%s, %q) = %q, want %q", tt.addr, tt.mode, got, tt.want)
			}
		})
	}
}

func TestRefusalLogHonoursTheClientAddressMode(t *testing.T) {
	tests := []struct {
		mode      string
		want      string
		wantNot   string
		wantCount string
	}{
		{"", "latest_client=203.0.113.0/24", "203.0.113.7", "refused=1 max_connections_per_client=2 latest_client="},
		{settings.LogClientIPFull, "latest_client=203.0.113.7", "203.0.113.0/24", "refused=1 "},
		{settings.LogClientIPOff, "refused=1 max_connections_per_client=2", "203.0.113", ""},
	}
	for _, tt := range tests {
		t.Run(tt.mode, func(t *testing.T) {
			// Arrange
			logger, logged := captureLog()
			limiter := newConnLimiter(8, 2)
			limiter.logIP = tt.mode
			limiter.log = logger
			limiter.mu.Lock()
			limiter.unlogged = 1
			limiter.mu.Unlock()

			// Act
			limiter.logRefusal(netip.MustParseAddr("203.0.113.7"))

			// Assert
			out := logged.String()
			if !strings.Contains(out, tt.want) || strings.Contains(out, tt.wantNot) || !strings.Contains(out, tt.wantCount) {
				t.Errorf("log = %s\nwant %q, not %q, with %q", out, tt.want, tt.wantNot, tt.wantCount)
			}
			if tt.mode == settings.LogClientIPOff && strings.Contains(out, "latest_client") {
				t.Errorf("off mode names a client: %s", out)
			}
		})
	}
}
