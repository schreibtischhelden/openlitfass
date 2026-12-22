package httpfetch

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRobotsTxtRules(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		robots  string
		path    string
		blocked bool
	}{
		{"no robots.txt (404)", "", "/events", false},
		{"disallowed for our token", "User-agent: openLitfass\nDisallow: /events\n", "/events", true},
		{"token matches case-insensitively", "User-agent: OPENLITFASS\nDisallow: /\n", "/events", true},
		{"other path allowed", "User-agent: openLitfass\nDisallow: /private\n", "/events", false},
		{"falls back to *", "User-agent: *\nDisallow: /\n", "/events", true},
		{"own group wins over *", "User-agent: *\nDisallow: /\n\nUser-agent: openLitfass\nAllow: /\n", "/events", false},
		{"other bots only", "User-agent: SomeBot\nDisallow: /\n", "/events", false},
		{"longest match wins", "User-agent: *\nDisallow: /events\nAllow: /events/public\n", "/events/public/1", false},
		{"query string is part of the path", "User-agent: *\nDisallow: /*?page=\n", "/events?page=2", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			rec := newUARecorder(t, tt.robots)
			tr := newPoliteTransport(http.DefaultTransport)

			// Act
			err := politeGet(context.Background(), tr, rec.URL+tt.path)

			// Assert
			gotBlocked := BlockReason(err) == BlockRobots
			if gotBlocked != tt.blocked {
				t.Fatalf("blocked = %v (err %v), want %v", gotBlocked, err, tt.blocked)
			}
			if tt.blocked && rec.hit(strings.SplitN(tt.path, "?", 2)[0]) {
				t.Errorf("blocked request reached the server")
			}
			if !tt.blocked && err != nil {
				t.Errorf("unexpected error: %v", err)
			}
		})
	}
}

func TestUnreadRobotsTxtDoesNotBlock(t *testing.T) {
	tests := []struct {
		name    string
		robots  http.HandlerFunc
		wantLog string
	}{
		{"503", func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "down", http.StatusServiceUnavailable)
		}, "answered 503"},
		{"500", func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "broken", http.StatusInternalServerError)
		}, "answered 500"},
		{"connection dropped", func(http.ResponseWriter, *http.Request) {
			panic(http.ErrAbortHandler)
		}, "unreachable"},
		{"body breaks off", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "1000")
			_, _ = w.Write([]byte("User-agent: *\nDisallow: /\n"))
		}, "could not be read"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			var reached atomic.Bool
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/robots.txt":
					tt.robots(w, r)
				case "/.well-known/tdmrep.json":
					http.NotFound(w, r)
				default:
					reached.Store(true)
				}
			}))
			defer srv.Close()
			logged := captureLog(t)

			// Act
			err := politeGet(context.Background(), newPoliteTransport(http.DefaultTransport), srv.URL+"/events")

			// Assert
			if err != nil || !reached.Load() {
				t.Fatalf("err = %v, request made = %v; want the request to go through", err, reached.Load())
			}
			if got := logged.String(); !strings.Contains(got, srv.URL+"/robots.txt "+tt.wantLog) || !strings.Contains(got, "no restrictions applied") {
				t.Errorf("log = %q, want a line on robots.txt with %q", got, tt.wantLog)
			}
		})
	}
}

func TestUnreadRobotsTxtLogHasNoControlCharacters(t *testing.T) {
	tests := []struct {
		name    string
		robots  func(*http.Request) (*http.Response, error)
		wantLog string
	}{
		{"status line with ESC and CR", func(req *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 500, Status: "500 Oops\x1b[31m\rFAKE", Body: http.NoBody, Request: req}, nil
		}, `answered 500 Oops\x1b[31m\rFAKE`},
		{"transport error with line feed", func(*http.Request) (*http.Response, error) {
			return nil, errors.New("x509: certificate is valid for evil.example\n2026/12/14 10:00:00 FAKE LOG LINE")
		}, `evil.example\n2026/12/14 10:00:00 FAKE LOG LINE`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			base := roundTripFunc(func(req *http.Request) (*http.Response, error) {
				switch req.URL.Path {
				case "/robots.txt":
					return tt.robots(req)
				case "/events":
					return &http.Response{StatusCode: 200, Status: "200 OK", Body: http.NoBody, Request: req}, nil
				default:
					return &http.Response{StatusCode: 404, Status: "404 Not Found", Body: http.NoBody, Request: req}, nil
				}
			})
			logged := captureLog(t)

			// Act
			err := politeGet(context.Background(), newPoliteTransport(base), "http://source.example/events")

			// Assert
			if err != nil {
				t.Fatalf("err = %v, want the request to go through", err)
			}
			got := logged.String()
			for _, line := range strings.Split(strings.TrimSuffix(got, "\n"), "\n") {
				if strings.ContainsFunc(line, isLogBreaking) {
					t.Errorf("log line %q holds raw control characters", line)
				}
			}
			if !strings.Contains(got, tt.wantLog) {
				t.Errorf("log = %q, want the escaped %q", got, tt.wantLog)
			}
		})
	}
}

func TestRobotsTxtTimeoutDoesNotBlock(t *testing.T) {
	// Arrange: robots.txt never answers; the cache's own client gives up
	// early instead of after robotsFetchTimeout.
	release := make(chan struct{})
	var reached atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			select {
			case <-release:
			case <-r.Context().Done():
			}
		case "/.well-known/tdmrep.json":
			http.NotFound(w, r)
		default:
			reached.Store(true)
		}
	}))
	defer srv.Close()
	defer close(release)
	tr := newPoliteTransport(http.DefaultTransport)
	tr.meta.Timeout = 50 * time.Millisecond
	logged := captureLog(t)

	// Act
	err := politeGet(context.Background(), tr, srv.URL+"/events")

	// Assert
	if err != nil || !reached.Load() {
		t.Fatalf("err = %v, request made = %v; want the request to go through", err, reached.Load())
	}
	if !strings.Contains(logged.String(), "/robots.txt unreachable") {
		t.Errorf("log = %q, want a line on the unreachable robots.txt", logged.String())
	}
}

func TestRobotsTxtHostDownFailsWithoutBlock(t *testing.T) {
	// Arrange: a host that no longer answers.
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL + "/events"
	srv.Close()
	captureLog(t)

	// Act
	err := politeGet(context.Background(), newPoliteTransport(http.DefaultTransport), url)

	// Assert: the source fails (and keeps its previous events), it is not
	// opted out.
	if err == nil || BlockReason(err) != "" {
		t.Fatalf("err = %v, want a plain connection error", err)
	}
}

func TestUnreadRobotsTxtIsLoggedOncePerRunAndRetriedSoon(t *testing.T) {
	// Arrange: robots.txt answers 500 at first, then disallows everything.
	var robotsHits atomic.Int32
	var recovered atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			robotsHits.Add(1)
			if !recovered.Load() {
				http.Error(w, "broken", http.StatusInternalServerError)
				return
			}
			_, _ = w.Write([]byte("User-agent: *\nDisallow: /\n"))
		case "/.well-known/tdmrep.json":
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	tr := newPoliteTransport(http.DefaultTransport)
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	tr.robots.now = func() time.Time { return now }
	logged := captureLog(t)
	lines := func() int { return strings.Count(logged.String(), "no restrictions applied") }
	get := func(path string) error { return politeGet(context.Background(), tr, srv.URL+path) }

	// Act
	errFirstRun := errors.Join(get("/a"), get("/b"))
	linesFirstRun, hitsFirstRun := lines(), robotsHits.Load()
	tr.robots.startRun()
	errSecondRun := get("/c")
	linesSecondRun, hitsSecondRun := lines(), robotsHits.Load()
	recovered.Store(true)
	now = now.Add(robotsErrorTTL + time.Minute)
	errAfterTTL := get("/d")

	// Assert
	if errFirstRun != nil || errSecondRun != nil {
		t.Fatalf("errors = %v, %v; want none while robots.txt answers 500", errFirstRun, errSecondRun)
	}
	if linesFirstRun != 1 || linesSecondRun != 2 {
		t.Errorf("log lines = %d after the first run, %d after the second; want 1, 2", linesFirstRun, linesSecondRun)
	}
	if hitsFirstRun != 1 || hitsSecondRun != 1 {
		t.Errorf("robots.txt fetched %d and %d times within %v; want 1, 1", hitsFirstRun, hitsSecondRun, robotsErrorTTL)
	}
	if BlockReason(errAfterTTL) != BlockRobots {
		t.Errorf("err after %v = %v, want the recovered robots.txt to block", robotsErrorTTL, errAfterTTL)
	}
}

func TestRobotsTxtCancelledContextIsNoBlock(t *testing.T) {
	t.Parallel()
	// Arrange
	rec := newUARecorder(t, "")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	// Act
	err := politeGet(ctx, newPoliteTransport(http.DefaultTransport), rec.URL+"/events")

	// Assert: the source ran out of time, the site said nothing.
	if err == nil || BlockReason(err) != "" {
		t.Fatalf("err = %v, want a plain context error", err)
	}
}

func TestRobotsTxtIsCachedPerOrigin(t *testing.T) {
	t.Parallel()
	// Arrange
	var robotsHits int
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			mu.Lock()
			robotsHits++
			mu.Unlock()
			w.Write([]byte("User-agent: *\nAllow: /\n"))
		}
	}))
	defer srv.Close()
	tr := newPoliteTransport(http.DefaultTransport)
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	tr.robots.now = func() time.Time { return now }

	// Act
	for _, p := range []string{"/a", "/b", "/c"} {
		if err := politeGet(context.Background(), tr, srv.URL+p); err != nil {
			t.Fatal(err)
		}
	}
	first := robotsHits
	now = now.Add(robotsTTL + time.Minute)
	if err := politeGet(context.Background(), tr, srv.URL+"/d"); err != nil {
		t.Fatal(err)
	}

	// Assert
	if first != 1 || robotsHits != 2 {
		t.Errorf("robots.txt fetched %d times for 3 requests, %d after expiry; want 1, 2", first, robotsHits)
	}
}

func TestRobotsTxtCheckedOnRedirectTarget(t *testing.T) {
	t.Parallel()
	// Arrange: /old is allowed but redirects into a disallowed path.
	var reached bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			w.Write([]byte("User-agent: *\nDisallow: /private\n"))
		case "/.well-known/tdmrep.json":
			http.NotFound(w, r)
		case "/old":
			http.Redirect(w, r, "/private/events", http.StatusFound)
		default:
			reached = true
		}
	}))
	defer srv.Close()

	// Act
	err := politeGet(context.Background(), newPoliteTransport(http.DefaultTransport), srv.URL+"/old")

	// Assert
	if BlockReason(err) != BlockRobots || reached {
		t.Errorf("err = %v, reached = %v; want a robots block before the redirect target", err, reached)
	}
}

// FuzzRobotsTxt serves arbitrary robots.txt bodies and checks arbitrary
// request paths against them. An unreadable file must never block, and
// nothing may panic.
func FuzzRobotsTxt(f *testing.F) {
	f.Add("User-agent: openLitfass\nDisallow: /events\nCrawl-delay: 5\n", "/events/1")
	f.Add("User-agent: *\nDisallow: /*?page=$\nAllow: /\n", "/e?page=2")
	f.Add("User-agent: *\nCrawl-delay: 99999999999999999999\n\xff\x00Disallow", "/%ff")
	f.Add("", "/")
	var body atomic.Value
	body.Store("")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(body.Load().(string)))
	}))
	f.Cleanup(srv.Close)
	quietLog(f)
	f.Fuzz(func(t *testing.T, robots, path string) {
		body.Store(robots)
		u, err := url.Parse(srv.URL + "/" + strings.TrimLeft(path, "/"))
		if err != nil {
			return
		}
		delay, err := newRobotsCache().check(context.Background(), newMetaClient(http.DefaultTransport, productToken), u)
		if err != nil && BlockReason(err) != BlockRobots {
			t.Errorf("unexpected error: %v", err)
		}
		if delay < 0 {
			t.Errorf("negative crawl delay %v", delay)
		}
	})
}

func quietLog(f *testing.F) {
	prev := log.Writer()
	log.SetOutput(io.Discard)
	f.Cleanup(func() { log.SetOutput(prev) })
}
