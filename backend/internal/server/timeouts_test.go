package server

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// download is what the handler of serveDownload saw of one response.
type download struct {
	written int64
	err     error
	took    time.Duration
}

// serveDownload starts a server with limits whose every response is size
// bytes long, written 32 KiB at a time as the file server does. The
// channel reports the first response once its handler is done.
func serveDownload(t *testing.T, limits serverLimits, size int64) (net.Listener, <-chan download) {
	t.Helper()
	return serveDownloadCrowded(t, limits, size, nil)
}

// serveDownloadCrowded is serveDownload with crowded as the listener's
// crowding report.
func serveDownloadCrowded(t *testing.T, limits serverLimits, size int64, crowded func() bool) (net.Listener, <-chan download) {
	return serveDownloadOn(t, listenLocal(t), limits, size, crowded)
}

// serveDownloadOn is serveDownloadCrowded on ln.
func serveDownloadOn(t *testing.T, ln net.Listener, limits serverLimits, size int64, crowded func() bool) (net.Listener, <-chan download) {
	t.Helper()
	done := make(chan download, 1)
	srv := limits.server(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
		start := time.Now()
		var d download
		chunk := make([]byte, 32<<10)
		for d.written < size && d.err == nil {
			var n int
			n, d.err = w.Write(chunk[:min(int64(len(chunk)), size-d.written)])
			d.written += int64(n)
		}
		d.took = time.Since(start)
		select {
		case done <- d:
		default: // a test that sends several requests does not look at them
		}
	}), crowded)
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return ln, done
}

// readAtPace reads the response on c in steps of chunk bytes with a pause
// after each and returns the length of the body.
func readAtPace(c net.Conn, chunk int, pause time.Duration) (int64, error) {
	_ = c.SetReadDeadline(time.Now().Add(30 * time.Second))
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	var total int64
	buf := make([]byte, chunk)
	for {
		n, err := io.ReadFull(resp.Body, buf)
		total += int64(n)
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) && total == resp.ContentLength {
				return total, nil
			}
			return total, err
		}
		time.Sleep(pause)
	}
}

func awaitDownload(t *testing.T, done <-chan download) download {
	t.Helper()
	select {
	case d := <-done:
		return d
	case <-time.After(20 * time.Second):
		t.Fatal("the response did not end")
		return download{}
	}
}

// testLimits are generous in every part; each test tightens the one it
// is about.
func testLimits() serverLimits {
	return serverLimits{
		header: 10 * time.Second, body: 10 * time.Second, idle: 10 * time.Second,
		stall: 10 * time.Second, grace: 10 * time.Second, minRate: 1, headerBytes: 64 << 10,
	}
}

func TestClientThatNeverReadsItsResponseLosesTheConnection(t *testing.T) {
	// Arrange: a response far larger than the socket buffers.
	const size = 256 << 20
	limits := testLimits()
	limits.stall = 300 * time.Millisecond
	ln, done := serveDownload(t, limits, size)

	// Act: the client asks and does not read.
	c := dial(t, ln)
	if _, err := fmt.Fprint(c, "GET / HTTP/1.1\r\nHost: test\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	d := awaitDownload(t, done)

	// Assert: the write was given up once the buffers were full.
	if !errors.Is(d.err, os.ErrDeadlineExceeded) {
		t.Errorf("write error %v, want a deadline", d.err)
	}
	if d.written >= size {
		t.Errorf("all %d bytes were written to a client that does not read", d.written)
	}
	if d.took > 10*time.Second {
		t.Errorf("gave up after %s, want about %s", d.took, limits.stall)
	}
}

func TestClientThatNeverReadsIsCutOffSoonerWhileCrowded(t *testing.T) {
	// Arrange: a long stall limit, a short one while crowded, and a crowded
	// listener.
	const size = 256 << 20
	limits := testLimits()
	limits.stall = time.Minute
	limits.crowdedStall = 300 * time.Millisecond
	ln, done := serveDownloadCrowded(t, limits, size, func() bool { return true })

	// Act: the client asks and does not read.
	c := dial(t, ln)
	if _, err := fmt.Fprint(c, "GET / HTTP/1.1\r\nHost: test\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	d := awaitDownload(t, done)

	// Assert: the write was given up after the short limit.
	if !errors.Is(d.err, os.ErrDeadlineExceeded) {
		t.Errorf("write error %v, want a deadline", d.err)
	}
	if d.took > 10*time.Second {
		t.Errorf("gave up after %s, want about %s", d.took, limits.crowdedStall)
	}
}

func TestClientReadingBelowTheMinimumRateLosesTheConnection(t *testing.T) {
	// Arrange: 64 MiB/s are required after 200 ms; no single write stalls.
	const size = 256 << 20
	limits := testLimits()
	limits.grace = 200 * time.Millisecond
	limits.minRate = 64 << 20
	ln, done := serveDownload(t, limits, size)

	// Act: the client keeps reading, at about 1 MiB/s.
	c := dial(t, ln)
	if _, err := fmt.Fprint(c, "GET / HTTP/1.1\r\nHost: test\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = readAtPace(c, 64<<10, 60*time.Millisecond) }()
	d := awaitDownload(t, done)

	// Assert
	if !errors.Is(d.err, os.ErrDeadlineExceeded) {
		t.Errorf("write error %v, want a deadline", d.err)
	}
	if d.written >= size {
		t.Errorf("all %d bytes were written to a client below the minimum rate", d.written)
	}
}

func TestSlowDownloadAboveTheMinimumRateCompletes(t *testing.T) {
	// Arrange: a download that takes several times longer than a write may
	// stall and than the grace period, at five times the minimum rate.
	const size = 16 << 20
	limits := testLimits()
	limits.stall = time.Second
	limits.grace = 100 * time.Millisecond
	limits.minRate = 1 << 20
	ln, done := serveDownload(t, limits, size)

	// Act: about 5 MiB/s, so a little over three seconds.
	c := dial(t, ln)
	if _, err := fmt.Fprint(c, "GET / HTTP/1.1\r\nHost: test\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	got, err := readAtPace(c, 256<<10, 50*time.Millisecond)
	d := awaitDownload(t, done)

	// Assert
	if err != nil || got != size {
		t.Errorf("read %d of %d bytes, err %v", got, size, err)
	}
	if d.err != nil {
		t.Errorf("write error %v", d.err)
	}
	if d.took < 2*limits.stall {
		t.Errorf("the download took %s, too short to show anything", d.took)
	}
}

func TestRequestBodyThatDripsInLosesTheConnection(t *testing.T) {
	// Arrange
	limits := testLimits()
	limits.body = 300 * time.Millisecond
	ln, _ := serveDownload(t, limits, 2)

	// Act: a body of 1,000 bytes is announced, one arrives.
	c := dial(t, ln)
	start := time.Now()
	if _, err := fmt.Fprint(c, "POST / HTTP/1.1\r\nHost: test\r\nContent-Length: 1000\r\n\r\nx"); err != nil {
		t.Fatal(err)
	}
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)

	// Assert: the server answers without the rest and closes.
	if err != nil {
		t.Fatalf("no answer: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if !resp.Close || !closedByServer(c) {
		t.Errorf("the connection is still open %s after a body that did not arrive", time.Since(start))
	}
}

func TestRequestWithItsWholeBodyKeepsTheConnection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Arrange: an in-memory connection, so the pause below runs on the
		// bubble's clock
		limits := testLimits()
		limits.body = 300 * time.Millisecond
		pipes := newPipeListener()
		serveDownloadOn(t, pipes, limits, 2, nil)
		c := pipes.dial(t)

		// Act: a complete request with a body, a pause longer than the body
		// timeout, a second request.
		if _, err := fmt.Fprint(c, "POST / HTTP/1.1\r\nHost: test\r\nContent-Length: 1\r\n\r\nx"); err != nil {
			t.Fatal(err)
		}
		_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
		resp, err := http.ReadResponse(bufio.NewReader(c), nil)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		time.Sleep(2 * limits.body)
		code, err := request(c, "/", 5*time.Second)

		// Assert
		if err != nil || code != http.StatusOK {
			t.Errorf("second request: status %d, err %v", code, err)
		}
	})
}

func TestIdleKeepAliveConnectionIsClosed(t *testing.T) {
	// Arrange
	limits := testLimits()
	limits.idle = 300 * time.Millisecond
	ln, _ := serveDownload(t, limits, 2)
	c := dial(t, ln)

	// Act: one request, then silence.
	code, err := request(c, "/", 5*time.Second)

	// Assert
	if err != nil || code != http.StatusOK {
		t.Fatalf("status %d, err %v", code, err)
	}
	if !closedByServer(c) {
		t.Errorf("the idle connection is still open")
	}
}

func TestRequestWithHugeHeadersIsRefused(t *testing.T) {
	// Arrange
	ln, _ := serveDownload(t, testLimits(), 2)
	c := dial(t, ln)

	// Act: 100 KiB of headers, 64 KiB are allowed.
	req := "GET / HTTP/1.1\r\nHost: test\r\nX-Padding: " + strings.Repeat("a", 100<<10) + "\r\n\r\n"
	go func() { _, _ = io.WriteString(c, req) }()
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusRequestHeaderFieldsTooLarge {
		t.Errorf("status %d, want 431", resp.StatusCode)
	}
}

func TestSiteServerUsesTheDefaultLimits(t *testing.T) {
	// Arrange
	inst, web := testInstance(t)
	s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public")}

	// Act
	srv, _ := s.publicServer(listenLocal(t))

	// Assert
	if srv.ReadHeaderTimeout != defaultServerLimits.header || srv.IdleTimeout != defaultServerLimits.idle ||
		srv.MaxHeaderBytes != defaultServerLimits.headerBytes {
		t.Errorf("header timeout %s, idle timeout %s, header bytes %d", srv.ReadHeaderTimeout, srv.IdleTimeout, srv.MaxHeaderBytes)
	}
	if srv.WriteTimeout != 0 || srv.ReadTimeout != 0 {
		t.Errorf("the site's server must not have fixed read or write timeouts (%s, %s): a large download takes minutes", srv.ReadTimeout, srv.WriteTimeout)
	}
}

func TestSiteCutsOffAClientThatDoesNotReadEventsJSON(t *testing.T) {
	// Arrange: a site with one slot and an events.json larger than the
	// socket buffers.
	inst, web := testInstance(t)
	big := `{"events":[],"pad":"` + strings.Repeat("x", 32<<20) + `"}`
	if err := os.WriteFile(inst.Path("data", "events.json"), []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}
	limits := testLimits()
	limits.stall = 300 * time.Millisecond
	s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public"), MaxConnections: 1, limits: limits}
	if err := s.Rebuild(t.Context()); err != nil {
		t.Fatal(err)
	}
	ln := listenLocal(t)
	srv, limited := s.publicServer(ln)
	go func() { _ = srv.Serve(limited) }()
	t.Cleanup(func() { _ = srv.Close() })

	// Act: the only slot goes to a client that asks for the file and does
	// not read it; a visitor arrives behind it.
	stuck := dial(t, ln)
	if _, err := fmt.Fprint(stuck, "GET /data/events.json HTTP/1.1\r\nHost: test\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, s.conns.Load(), "the stuck connection", func() bool { open, _, _ := s.conns.Load().stats(); return open == 1 })
	code, err := request(dial(t, ln), "/healthz", 10*time.Second)

	// Assert: the visitor is served without the stuck client going away.
	if err != nil || code != http.StatusOK {
		t.Errorf("visitor behind a client that does not read: status %d, err %v", code, err)
	}
}

func TestHealthListenerAnswersWhileTheSiteIsFull(t *testing.T) {
	// Arrange: a site with one slot, held by an unfinished request, and
	// the health listener.
	inst, web := testInstance(t)
	s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public"), MaxConnections: 1}
	if err := s.Rebuild(t.Context()); err != nil {
		t.Fatal(err)
	}
	ln := listenLocal(t)
	srv, limited := s.publicServer(ln)
	go func() { _ = srv.Serve(limited) }()
	t.Cleanup(func() { _ = srv.Close() })
	healthLn := listenLocal(t)
	healthSrv := internalServer("", s.HealthHandler(), nil, "")
	go func() { _ = healthSrv.Serve(healthLn) }()
	t.Cleanup(func() { _ = healthSrv.Close() })
	if _, err := fmt.Fprint(dial(t, ln), "GET / HTTP/1.1\r\n"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, s.conns.Load(), "the stuck connection", func() bool { open, _, _ := s.conns.Load().stats(); return open == 1 })

	// Act
	_, siteErr := request(dial(t, ln), "/healthz", 300*time.Millisecond)
	health := dial(t, healthLn)
	healthCode, healthErr := request(health, "/healthz", 5*time.Second)
	siteCode, _ := request(health, "/", 5*time.Second)

	// Assert: the health listener answers, and only /healthz.
	if !errors.Is(siteErr, os.ErrDeadlineExceeded) {
		t.Errorf("site at the limit: err %v, want no answer yet", siteErr)
	}
	if healthErr != nil || healthCode != http.StatusOK {
		t.Errorf("health listener: status %d, err %v", healthCode, healthErr)
	}
	if siteCode != http.StatusNotFound {
		t.Errorf("the health listener served / with status %d", siteCode)
	}
}
