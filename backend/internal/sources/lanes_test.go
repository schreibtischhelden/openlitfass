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

	"openlitfass/backend/internal/httpfetch"
	"openlitfass/backend/internal/model"
)

func TestLaneKey(t *testing.T) {
	cases := map[string]string{
		"https://example.org/feed.ics":       "example.org",
		"https://WWW.Example.org./x":         "example.org",
		"http://www.example.org:8080/x":      "example.org:8080",
		"https://events.example.org/x":       "events.example.org",
		"https://[2001:db8::1]:8443/feed":    "[2001:db8::1]:8443",
		"":                                   "",
		"not a url":                          "",
		"https://%zz":                        "",
		"/relative/path":                     "",
		"  https://www.example.org/padded  ": "example.org",
	}
	for in, want := range cases {
		if got := laneKey(in); got != want {
			t.Errorf("laneKey(%q) = %q, want %q", in, got, want)
		}
	}
}

// fakeSource returns its events after delay, or err.
type fakeSource struct {
	name  string
	delay time.Duration
	err   error
	fetch func(ctx context.Context) error
}

func (f *fakeSource) Name() string { return f.name }

func (f *fakeSource) Fetch(ctx context.Context) ([]model.Event, error) {
	if f.fetch != nil {
		if err := f.fetch(ctx); err != nil {
			return nil, err
		}
	}
	if f.delay > 0 {
		if err := httpfetch.Sleep(ctx, f.delay); err != nil {
			return nil, err
		}
	}
	if f.err != nil {
		return nil, f.err
	}
	return []model.Event{{ID: f.name}}, nil
}

func TestGroupLanesKeepsOrderAndGroupsByHost(t *testing.T) {
	// Arrange
	all := []Source{
		withLane(&fakeSource{name: "a1"}, "a.example"),
		withLane(&fakeSource{name: "b1"}, "b.example"),
		&fakeSource{name: "inbox"},
		withLane(&fakeSource{name: "a2"}, "a.example"),
		&fakeSource{name: "own"},
	}

	// Act
	lanes := groupLanes(all)

	// Assert
	want := [][]int{{0, 3}, {1}, {2}, {4}}
	if fmt.Sprint(lanes) != fmt.Sprint(want) {
		t.Errorf("lanes = %v, want %v", lanes, want)
	}
}

func TestFetchAllRunsHostsInParallelButOneSourcePerHost(t *testing.T) {
	// Arrange: 3 sources on each of 6 hosts, each taking a moment and
	// counting how many run at once, overall and per host.
	var mu sync.Mutex
	running, maxRunning := 0, 0
	perHost := map[string]int{}
	var all []Source
	for h := range 6 {
		host := fmt.Sprintf("h%d.example", h)
		for s := range 3 {
			all = append(all, withLane(&fakeSource{name: fmt.Sprintf("%s/%d", host, s), fetch: func(ctx context.Context) error {
				mu.Lock()
				running++
				perHost[host]++
				maxRunning = max(maxRunning, running)
				if perHost[host] > 1 {
					t.Errorf("two sources of %s ran at the same time", host)
				}
				mu.Unlock()
				err := httpfetch.Sleep(ctx, 20*time.Millisecond)
				mu.Lock()
				running--
				perHost[host]--
				mu.Unlock()
				return err
			}}, host))
		}
	}

	// Act
	out := FetchAll(context.Background(), all)

	// Assert
	if maxRunning > fetchWorkers || maxRunning < 2 {
		t.Errorf("at most %d sources ran at once, want between 2 and %d", maxRunning, fetchWorkers)
	}
	for i, o := range out {
		if o.Err != nil || len(o.Events) != 1 || o.Events[0].ID != all[i].Name() {
			t.Errorf("outcome %d = %+v, want the events of %s", i, o, all[i].Name())
		}
	}
}

func TestHostTimeoutSkipsTheHostsLaterSources(t *testing.T) {
	// Arrange: the first source of a host runs into its time limit.
	seen := &hostTimeouts{byLane: map[string]string{}}
	slow := &hostTimeoutSource{inner: withTimeout(&fakeSource{name: "slow", delay: time.Second}, 10*time.Millisecond), lane: "dead.example", seen: seen}
	next := &hostTimeoutSource{inner: &fakeSource{name: "next"}, lane: "dead.example", seen: seen}
	other := &hostTimeoutSource{inner: &fakeSource{name: "other"}, lane: "live.example", seen: seen}

	// Act
	_, slowErr := slow.Fetch(context.Background())
	_, nextErr := next.Fetch(context.Background())
	otherEvents, otherErr := other.Fetch(context.Background())

	// Assert
	if !errors.Is(slowErr, context.DeadlineExceeded) {
		t.Fatalf("slow: err = %v, want deadline exceeded", slowErr)
	}
	var skipped *HostTimeoutError
	if !errors.As(nextErr, &skipped) || skipped.Source != "slow" || skipped.Host != "dead.example" {
		t.Errorf("next: err = %v, want a HostTimeoutError naming slow", nextErr)
	}
	if otherErr != nil || len(otherEvents) != 1 {
		t.Errorf("other host: %v, %v; want its events", otherEvents, otherErr)
	}
}

func TestHostTimeoutIgnoresAnswersAndTheRunsEnd(t *testing.T) {
	cases := map[string]error{
		"http error": errors.New("GET https://x.example/feed: 500 Internal Server Error"),
		"rate limit": &httpfetch.BlockedError{Reason: httpfetch.BlockRateLimit, URL: "https://x.example/", Detail: "429"},
		"robots":     &httpfetch.BlockedError{Reason: httpfetch.BlockRobots, URL: "https://x.example/", Detail: "disallowed"},
	}
	for name, err := range cases {
		t.Run(name, func(t *testing.T) {
			// Arrange
			seen := &hostTimeouts{byLane: map[string]string{}}
			first := &hostTimeoutSource{inner: &fakeSource{name: "first", err: err}, lane: "x.example", seen: seen}
			second := &hostTimeoutSource{inner: &fakeSource{name: "second"}, lane: "x.example", seen: seen}

			// Act
			_, _ = first.Fetch(context.Background())
			_, secondErr := second.Fetch(context.Background())

			// Assert
			if secondErr != nil {
				t.Errorf("second source: err = %v, want it fetched", secondErr)
			}
		})
	}

	t.Run("end of the run", func(t *testing.T) {
		// Arrange: the run's own context ends, not the source's limit.
		seen := &hostTimeouts{byLane: map[string]string{}}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
		defer cancel()
		first := &hostTimeoutSource{inner: &fakeSource{name: "first", delay: time.Second}, lane: "x.example", seen: seen}

		// Act
		_, err := first.Fetch(ctx)

		// Assert
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err = %v, want deadline exceeded", err)
		}
		if _, ok := seen.get("x.example"); ok {
			t.Error("the end of the run marked the host as timed out")
		}
	})
}

func TestStartRunForgetsTimedOutHosts(t *testing.T) {
	// Arrange
	timedOutHosts.set("forgotten.example", "slow")

	// Act
	StartRun()

	// Assert
	if _, ok := timedOutHosts.get("forgotten.example"); ok {
		t.Error("a host that timed out in the last run is still skipped")
	}
}

func TestFetchAllStepToAnotherLanesHostOnlyWaits(t *testing.T) {
	// Arrange: two sources in different lanes both request the same host,
	// as a step source does when a step names another host than its URL.
	// The host serves one request at a time (the per-host throttle).
	const delay = 150 * time.Millisecond
	var inFlight, maxInFlight atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt", "/.well-known/tdmrep.json":
			http.NotFound(w, r)
			return
		}
		n := inFlight.Add(1)
		defer inFlight.Add(-1)
		for {
			m := maxInFlight.Load()
			if n <= m || maxInFlight.CompareAndSwap(m, n) {
				break
			}
		}
		time.Sleep(delay)
		_, _ = io.WriteString(w, "ok")
	}))
	defer srv.Close()
	get := func(ctx context.Context) error {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/shared", nil)
		if err != nil {
			return err
		}
		resp, err := httpfetch.Client().Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		_, err = io.Copy(io.Discard, resp.Body)
		return err
	}
	all := []Source{
		withLane(hardenWithin(&fakeSource{name: "own-host", fetch: get}, 5*time.Second), "a.example"),
		withLane(hardenWithin(&fakeSource{name: "step-to-it", fetch: get}, 5*time.Second), "b.example"),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Act
	t0 := time.Now()
	out := FetchAll(ctx, all)
	took := time.Since(t0)

	// Assert: both got through, one after the other, well before any limit.
	for i, o := range out {
		if o.Err != nil {
			t.Errorf("%s: %v", all[i].Name(), o.Err)
		}
	}
	if maxInFlight.Load() != 1 {
		t.Errorf("%d requests to the host ran at once, want 1", maxInFlight.Load())
	}
	if took < 2*delay || took > 5*time.Second {
		t.Errorf("took %s, want about %s (waiting, no deadlock)", took, 2*delay)
	}
}
