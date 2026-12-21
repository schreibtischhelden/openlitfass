package sources

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"

	"openlitfass/backend/internal/httpfetch"
	"openlitfass/backend/internal/model"
)

// fetchWorkers is how many sources FetchAll fetches at the same time. The
// sources of one host never run at the same time (see FetchAll), so this
// only bounds the parallelism across hosts: a few goroutines and at most
// fetchWorkers response bodies in memory.
const fetchWorkers = 4

// Outcome is the result of one source in FetchAll.
type Outcome struct {
	Events   []model.Event
	Err      error
	Duration time.Duration
	// CacheHits counts responses the server confirmed unchanged (304),
	// served from the HTTP cache.
	CacheHits int
}

// FetchAll fetches every source and returns their outcomes in the order
// of all.
//
// The sources are put into lanes by the host of their URL (laneKey); a
// source without one gets a lane of its own. A lane runs its sources one
// after the other, in the order of all, and up to fetchWorkers lanes run
// at the same time, in the order of their first source. So a host that
// hangs holds up only its own lane, while the per-host throttle
// (package httpfetch) still sees at most one request per host at a time.
//
// The lane of a step source is the host of its main URL; a step may
// request another host, which can be the host of another lane running at
// the same time. The request then waits for that host's slot like any
// other. That costs time, never a deadlock: a source holds a slot only
// while its own request is in flight and never waits for a second one
// meanwhile, and every wait ends with the source's context.
//
// When a source of a lane runs into a time limit (withHostTimeouts), the
// lane's remaining sources fail at once for this run instead of each
// waiting for the same host until their own limit.
func FetchAll(ctx context.Context, all []Source) []Outcome {
	out := make([]Outcome, len(all))
	lanes := make(chan []int, len(all))
	for _, lane := range groupLanes(all) {
		lanes <- lane
	}
	close(lanes)

	var wg sync.WaitGroup
	for range min(fetchWorkers, len(all)) {
		wg.Go(func() {
			for lane := range lanes {
				for _, i := range lane {
					// Every source went through harden(): a panic or a
					// hang inside one surfaces as an ordinary error here.
					t0 := time.Now()
					sctx, stats := httpfetch.WithFetchStats(ctx)
					events, err := all[i].Fetch(sctx)
					out[i] = Outcome{Events: events, Err: err, Duration: time.Since(t0), CacheHits: stats.CacheHits()}
				}
			}
		})
	}
	wg.Wait()
	return out
}

// groupLanes returns the indices of all grouped by laneOf, the lanes in
// the order of their first source.
func groupLanes(all []Source) [][]int {
	var lanes [][]int
	byKey := map[string]int{}
	for i, src := range all {
		key := laneOf(src)
		if key == "" {
			lanes = append(lanes, []int{i})
			continue
		}
		if n, ok := byKey[key]; ok {
			lanes[n] = append(lanes[n], i)
			continue
		}
		byKey[key] = len(lanes)
		lanes = append(lanes, []int{i})
	}
	return lanes
}

// laneKey is the lane of a source fetching rawURL: its host name in lower
// case without a leading "www." (the variant a redirect may switch to, see
// httpfetch) and with the port if the URL names one. "" means the URL
// names no host.
func laneKey(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return ""
	}
	host := strings.TrimPrefix(httpfetch.CanonicalHost(u.Hostname()), "www.")
	if host == "" {
		return ""
	}
	if port := u.Port(); port != "" {
		return net.JoinHostPort(host, port)
	}
	return host
}

// lanedSource carries the lane of a source for FetchAll; it is the
// outermost wrapper (see All).
type lanedSource struct {
	Source
	lane string
}

func withLane(src Source, lane string) Source {
	if lane == "" {
		return src
	}
	return &lanedSource{Source: src, lane: lane}
}

func laneOf(src Source) string {
	if l, ok := src.(*lanedSource); ok {
		return l.lane
	}
	return ""
}

// HostTimeoutError means a source was not fetched because an earlier
// source of the same host ran into its time limit in this run. Like any
// failure, the source keeps its previous events.
type HostTimeoutError struct {
	Host   string
	Source string // the source that timed out
}

func (e *HostTimeoutError) Error() string {
	return fmt.Sprintf("skipped: %s did not answer source %q in time earlier in this run", e.Host, e.Source)
}

// timedOutHosts remembers, for one run, which lanes had a source run into
// its time limit; StartRun clears it.
var timedOutHosts = &hostTimeouts{byLane: map[string]string{}}

type hostTimeouts struct {
	mu     sync.Mutex
	byLane map[string]string // lane -> name of the source that timed out
}

func (h *hostTimeouts) reset() {
	h.mu.Lock()
	defer h.mu.Unlock()
	clear(h.byLane)
}

func (h *hostTimeouts) get(lane string) (string, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	name, ok := h.byLane[lane]
	return name, ok
}

func (h *hostTimeouts) set(lane, name string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.byLane[lane]; !ok {
		h.byLane[lane] = name
	}
}

// withHostTimeouts skips inner if an earlier source of lane timed out in
// this run, and records lane when inner times out itself. It sits inside
// withStatusTracking, so a skip shows in the source file like any failure.
func withHostTimeouts(inner Source, lane string) Source {
	if lane == "" {
		return inner
	}
	return &hostTimeoutSource{inner: inner, lane: lane, seen: timedOutHosts}
}

type hostTimeoutSource struct {
	inner Source
	lane  string
	seen  *hostTimeouts
}

func (s *hostTimeoutSource) Name() string { return s.inner.Name() }

func (s *hostTimeoutSource) Fetch(ctx context.Context) ([]model.Event, error) {
	if name, ok := s.seen.get(s.lane); ok {
		return nil, &HostTimeoutError{Host: s.lane, Source: name}
	}
	events, err := s.inner.Fetch(ctx)
	// The end of the whole run is no sign of a slow host: then every
	// source fails anyway.
	if err != nil && ctx.Err() == nil && isTimeout(err) {
		s.seen.set(s.lane, s.inner.Name())
	}
	return events, err
}

// isTimeout reports whether err is a time limit running out - the
// source's own (context.DeadlineExceeded) or a network timeout - rather
// than an answer such as an HTTP error, a rate limit or a robots.txt
// block.
func isTimeout(err error) bool {
	if httpfetch.BlockReason(err) != "" {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// StartRun marks the start of a fetch run: the transport's per-run state
// is reset (httpfetch.StartRun: rate limits whose Retry-After has passed,
// the once-per-run robots.txt log lines) and hosts that timed out in an
// earlier run are tried again (withHostTimeouts).
func StartRun() {
	timedOutHosts.reset()
	httpfetch.StartRun()
}
