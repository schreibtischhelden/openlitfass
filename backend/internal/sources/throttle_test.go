package sources

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeClock replaces the throttle's clock: sleeping only moves it forward
// and records how long was waited.
type fakeClock struct {
	mu    sync.Mutex
	t     time.Time
	slept []time.Duration
}

func newFakeClock() *fakeClock {
	return &fakeClock{t: time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)}
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) sleep(_ context.Context, d time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
	c.slept = append(c.slept, d)
	return nil
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func (c *fakeClock) waits() []time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]time.Duration(nil), c.slept...)
}

// throttledTransport is a fresh politeTransport on clk.
func throttledTransport(clk *fakeClock) *politeTransport {
	tr := newPoliteTransport(http.DefaultTransport)
	tr.throttle.now, tr.throttle.sleep = clk.now, clk.sleep
	return tr
}

// site serves robots (404 if empty) and answers every other path with
// handler, counting the requests per path.
type site struct {
	*httptest.Server
	mu   sync.Mutex
	hits map[string]int
}

func newSite(t *testing.T, robots string, handler http.HandlerFunc) *site {
	t.Helper()
	s := &site{hits: map[string]int{}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			if robots == "" {
				http.NotFound(w, r)
				return
			}
			fmt.Fprint(w, robots)
			return
		}
		s.mu.Lock()
		s.hits[r.URL.Path]++
		s.mu.Unlock()
		handler(w, r)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *site) hitsOf(path string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hits[path]
}

func ok(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "ok") }

func TestCrawlDelaySpacesRequestsToAHost(t *testing.T) {
	tests := []struct {
		name   string
		robots string
		want   []time.Duration
	}{
		{"no Crawl-delay", "User-agent: *\nAllow: /\n", nil},
		{"Crawl-delay for *", "User-agent: *\nCrawl-delay: 5\n", []time.Duration{5 * time.Second, 5 * time.Second}},
		{"own group wins", "User-agent: *\nCrawl-delay: 1\n\nUser-agent: openLitfass\nCrawl-delay: 3\n", []time.Duration{3 * time.Second, 3 * time.Second}},
		{"absurd value is capped", "User-agent: *\nCrawl-delay: 3600\n", []time.Duration{maxCrawlDelay, maxCrawlDelay}},
		{"no robots.txt", "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			srv := newSite(t, tt.robots, ok)
			clk := newFakeClock()
			tr := throttledTransport(clk)

			// Act: three requests in a row
			for _, path := range []string{"/a", "/b", "/c"} {
				if err := politeGet(context.Background(), tr, srv.URL+path); err != nil {
					t.Fatal(err)
				}
			}

			// Assert
			got := clk.waits()
			if fmt.Sprint(got) != fmt.Sprint(tt.want) {
				t.Errorf("waits = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCrawlDelayCountsFromTheLastStart(t *testing.T) {
	// Arrange: 4 of the 5 seconds have already passed
	srv := newSite(t, "User-agent: *\nCrawl-delay: 5\n", ok)
	clk := newFakeClock()
	tr := throttledTransport(clk)
	if err := politeGet(context.Background(), tr, srv.URL+"/a"); err != nil {
		t.Fatal(err)
	}
	clk.advance(4 * time.Second)

	// Act
	err := politeGet(context.Background(), tr, srv.URL+"/b")

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if got := clk.waits(); len(got) != 1 || got[0] != time.Second {
		t.Errorf("waits = %v, want [1s]", got)
	}
}

func TestCrawlDelayNotReadWithIgnoreRobots(t *testing.T) {
	// Arrange
	srv := newSite(t, "User-agent: *\nCrawl-delay: 5\n", ok)
	clk := newFakeClock()
	tr := throttledTransport(clk)
	ctx := withRobotsIgnored(context.Background())

	// Act
	for _, path := range []string{"/a", "/b"} {
		if err := politeGet(ctx, tr, srv.URL+path); err != nil {
			t.Fatal(err)
		}
	}

	// Assert
	if got := clk.waits(); len(got) != 0 {
		t.Errorf("waits = %v, want none: robots.txt is not read", got)
	}
}

func TestCrawlDelayBeyondTheTimeLimitFailsAtOnce(t *testing.T) {
	// Arrange: real clock, a 30 s Crawl-delay and one second left
	srv := newSite(t, "User-agent: *\nCrawl-delay: 30\n", ok)
	tr := newPoliteTransport(http.DefaultTransport)
	if err := politeGet(context.Background(), tr, srv.URL+"/a"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	start := time.Now()

	// Act
	err := politeGet(ctx, tr, srv.URL+"/b")

	// Assert
	if err == nil || BlockReason(err) != "" {
		t.Fatalf("err = %v, want an ordinary error, not a block", err)
	}
	if took := time.Since(start); took > 500*time.Millisecond {
		t.Errorf("took %s, want an immediate error", took)
	}
	if n := srv.hitsOf("/b"); n != 0 {
		t.Errorf("/b requested %d times, want 0", n)
	}
}

func TestOneRequestPerHostAtATime(t *testing.T) {
	// Arrange: each request takes a moment; note the most at once
	var inFlight, most atomic.Int32
	srv := newSite(t, "", func(w http.ResponseWriter, _ *http.Request) {
		n := inFlight.Add(1)
		for {
			m := most.Load()
			if n <= m || most.CompareAndSwap(m, n) {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
		inFlight.Add(-1)
		fmt.Fprint(w, "ok")
	})
	tr := newPoliteTransport(http.DefaultTransport)

	// Act: five sources asking at the same time
	var wg sync.WaitGroup
	errs := make(chan error, 5)
	for i := range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- politeGet(context.Background(), tr, fmt.Sprintf("%s/%d", srv.URL, i))
		}()
	}
	wg.Wait()
	close(errs)

	// Assert
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := most.Load(); got != 1 {
		t.Errorf("at most %d requests at once, want 1", got)
	}
}

func TestHostIsBusyUntilTheBodyIsClosed(t *testing.T) {
	// Arrange: the first response is open, not yet read
	srv := newSite(t, "", ok)
	tr := newPoliteTransport(http.DefaultTransport)
	client := &http.Client{Transport: tr}
	first, err := client.Get(srv.URL + "/first")
	if err != nil {
		t.Fatal(err)
	}

	// Act
	done := make(chan error, 1)
	go func() { done <- politeGet(context.Background(), tr, srv.URL+"/second") }()
	time.Sleep(50 * time.Millisecond)
	waited := srv.hitsOf("/second") == 0
	_, _ = io.Copy(io.Discard, first.Body)
	first.Body.Close()

	// Assert
	if !waited {
		t.Error("second request started while the first body was open")
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("second request still waiting after the first body was closed")
	}
}

func TestRedirectToTheSameHostDoesNotDeadlock(t *testing.T) {
	// Arrange
	srv := newSite(t, "", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/old" {
			http.Redirect(w, r, "/new", http.StatusMovedPermanently)
			return
		}
		fmt.Fprint(w, "ok")
	})
	tr := newPoliteTransport(http.DefaultTransport)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Act
	err := politeGet(ctx, tr, srv.URL+"/old")

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if srv.hitsOf("/new") != 1 {
		t.Error("redirect target was not requested")
	}
}

func TestRateLimitBlocksTheHostForTheRun(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		retryAfter string
		blocked    bool
	}{
		{"429 with seconds", http.StatusTooManyRequests, "120", true},
		{"429 without Retry-After", http.StatusTooManyRequests, "", true},
		{"503 with HTTP date", http.StatusServiceUnavailable, "Thu, 03 Dec 2026 13:00:00 GMT", true},
		{"503 without Retry-After is an ordinary error", http.StatusServiceUnavailable, "", false},
		{"500 is an ordinary error", http.StatusInternalServerError, "120", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			srv := newSite(t, "", func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/busy" {
					if tt.retryAfter != "" {
						w.Header().Set("Retry-After", tt.retryAfter)
					}
					w.WriteHeader(tt.status)
					return
				}
				fmt.Fprint(w, "ok")
			})
			tr := throttledTransport(newFakeClock())

			// Act
			first := politeGet(context.Background(), tr, srv.URL+"/busy")
			second := politeGet(context.Background(), tr, srv.URL+"/other")

			// Assert
			if !tt.blocked {
				if first != nil || second != nil || srv.hitsOf("/other") != 1 {
					t.Fatalf("errors %v / %v, /other hit %d times; want the responses passed on and the host still asked",
						first, second, srv.hitsOf("/other"))
				}
				return
			}
			var b *BlockedError
			if !errors.As(first, &b) || b.Reason != BlockRateLimit {
				t.Fatalf("first err = %v, want BlockedError %q", first, BlockRateLimit)
			}
			if BlockReason(second) != BlockRateLimit {
				t.Errorf("second err = %v, want BlockedError %q", second, BlockRateLimit)
			}
			if n := srv.hitsOf("/other"); n != 0 {
				t.Errorf("/other requested %d times after the rate limit, want 0", n)
			}
		})
	}
}

func TestRateLimitIsLiftedInALaterRunAfterRetryAfter(t *testing.T) {
	tests := []struct {
		name       string
		retryAfter string
		later      time.Duration
		blocked    bool
	}{
		{"no Retry-After: next run asks again", "", time.Second, false},
		{"Retry-After not yet passed", "120", 60 * time.Second, true},
		{"Retry-After passed", "120", 121 * time.Second, false},
		{"absurd Retry-After is capped", "999999999", maxRetryAfter + time.Second, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange: one run hit the rate limit
			busy := true
			srv := newSite(t, "", func(w http.ResponseWriter, _ *http.Request) {
				if busy {
					if tt.retryAfter != "" {
						w.Header().Set("Retry-After", tt.retryAfter)
					}
					w.WriteHeader(http.StatusTooManyRequests)
					return
				}
				fmt.Fprint(w, "ok")
			})
			clk := newFakeClock()
			tr := throttledTransport(clk)
			if err := politeGet(context.Background(), tr, srv.URL+"/events"); BlockReason(err) != BlockRateLimit {
				t.Fatalf("setup: err = %v, want rate-limit", err)
			}
			busy = false
			clk.advance(tt.later)

			// Act: the next run
			tr.throttle.startRun()
			err := politeGet(context.Background(), tr, srv.URL+"/events")

			// Assert
			if got := BlockReason(err) == BlockRateLimit; got != tt.blocked {
				t.Errorf("blocked = %v (err %v), want %v", got, err, tt.blocked)
			}
		})
	}
}

func TestParseRetryAfter(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		in    string
		want  time.Duration
		valid bool
	}{
		{"120", 120 * time.Second, true},
		{" 5 ", 5 * time.Second, true},
		{"0", 0, true},
		{"-5", 0, true},
		{"Thu, 03 Dec 2026 12:10:00 GMT", 10 * time.Minute, true},
		{"Thu, 03 Dec 2026 11:00:00 GMT", 0, true},
		{"99999999999999999", maxRetryAfter + time.Second, true},
		{"", 0, false},
		{"soon", 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			// Act
			got, valid := parseRetryAfter(tt.in, now)

			// Assert
			if got != tt.want || valid != tt.valid {
				t.Errorf("parseRetryAfter(%q) = %s, %v; want %s, %v", tt.in, got, valid, tt.want, tt.valid)
			}
		})
	}
}

func TestPacerWaitsForTheLongerCrawlDelay(t *testing.T) {
	// Arrange: requestDelaySeconds would allow the request now, the host's
	// Crawl-delay only in 80 ms; each request has 60 ms of its own
	ready := time.Now().Add(80 * time.Millisecond)
	p := &pacer{delay: 10 * time.Millisecond, timeout: 60 * time.Millisecond,
		readyAt: func(context.Context, string) time.Time { return ready }}
	var started time.Time
	var left time.Duration

	// Act
	err := p.do(context.Background(), "https://example.org/", func(ctx context.Context) error {
		started = time.Now()
		deadline, _ := ctx.Deadline()
		left = time.Until(deadline)
		return nil
	})

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if started.Before(ready) {
		t.Errorf("request started %s before the host allowed it", ready.Sub(started))
	}
	if left < 40*time.Millisecond {
		t.Errorf("request had %s of its time limit left, want the wait not to count", left)
	}
}

func TestStepSourceStopsAtARateLimit(t *testing.T) {
	// Arrange: the first of three forEach requests is rate-limited
	srv := newSite(t, "", func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/index.json":
			fmt.Fprint(w, `{"data":[{"id":"1"},{"id":"2"},{"id":"3"}]}`)
		case r.URL.Query().Get("id") == "1":
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			fmt.Fprint(w, `[]`)
		}
	})
	cfg := stepConfig(t, `{
  "type": "json",
  "steps": [{"type": "json", "url": "`+srv.URL+`/index.json", "collect": {"ids": {"path": "data.*.id"}}}],
  "url": "`+srv.URL+`/events",
  "forEach": {"var": "ids", "param": "id"},
  "mapping": {"title": {"path": "title"}}
}`)
	src := newStepSource(cfg, newTypedSource)

	// Act
	_, err := src.Fetch(context.Background())

	// Assert
	if BlockReason(err) != BlockRateLimit {
		t.Fatalf("err = %v, want BlockedError %q", err, BlockRateLimit)
	}
	if n := srv.hitsOf("/events"); n != 1 {
		t.Errorf("/events requested %d times, want 1", n)
	}
}
