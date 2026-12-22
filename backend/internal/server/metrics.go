package server

import (
	"fmt"
	"io"
	"maps"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"openlitfass/backend/internal/app"
	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/httpfetch"
	"openlitfass/backend/internal/settings"
	"openlitfass/backend/internal/writer"
)

// blockReasons are the values of openlitfass_source_blocked{reason}.
var blockReasons = []string{httpfetch.BlockRobots, httpfetch.BlockTDM, httpfetch.BlockNoindex, httpfetch.BlockAuth, httpfetch.BlockRateLimit}

// Prometheus metrics in the text exposition format (version 0.0.4),
// written by hand - the format is simple and this keeps the core free of
// the Prometheus client library.

// metricsState is the part of the server state only /metrics needs.
// Guarded by Server.mu.
type metricsState struct {
	fetchRuns map[string]uint64        // result -> count: ok, partial, failed, error, nothing
	builds    map[string]uint64        // result -> count: ok, failed
	requests  map[string]uint64        // status class -> count: 2xx, 3xx, 4xx, 5xx
	durations map[string]*durationHist // status class -> request durations
	lastFetch *app.FetchResult
	events    eventStats
}

type eventStats struct {
	loaded     bool
	total      int
	cancelled  int
	merged     int // shown events reported by more than one source
	bySource   map[string]int
	byCategory map[string]int
}

func (m *metricsState) init() {
	if m.fetchRuns == nil {
		m.fetchRuns = map[string]uint64{}
		m.builds = map[string]uint64{}
		m.requests = map[string]uint64{}
		m.durations = map[string]*durationHist{}
	}
}

// fetchResultLabel classifies a run for openlitfass_fetch_runs_total.
func fetchResultLabel(res app.FetchResult, err error) string {
	switch {
	case err != nil:
		return "error"
	case !res.Written && len(res.Failed) > 0:
		return "failed"
	case !res.Written:
		return "nothing"
	case len(res.Failed) > 0:
		return "partial"
	default:
		return "ok"
	}
}

// loadEventStats reads the instance's current data/events.json, so event
// gauges are right even when serve doesn't fetch itself (OL_FETCH_INTERVAL=0).
func (s *Server) loadEventStats() eventStats {
	evs, err := writer.LoadPrevious(s.Instance.EventsOutput())
	st := eventStats{loaded: err == nil, bySource: map[string]int{}, byCategory: map[string]int{}}
	for _, e := range evs {
		st.total++
		if e.Cancelled {
			st.cancelled++
		}
		if len(e.Sources) > 1 {
			st.merged++
		}
		st.bySource[e.SourceName]++
		st.byCategory[e.Category]++
	}
	return st
}

type metricWriter struct {
	w    io.Writer
	seen map[string]bool
}

func (m *metricWriter) head(name, typ, help string) {
	if m.seen[name] {
		return
	}
	m.seen[name] = true
	fmt.Fprintf(m.w, "# HELP %s %s\n# TYPE %s %s\n", name, help, name, typ)
}

func (m *metricWriter) val(name string, labels []string, v float64) {
	fmt.Fprintf(m.w, "%s%s %s\n", name, labelString(labels), formatFloat(v))
}

func labelString(kv []string) string {
	if len(kv) == 0 {
		return ""
	}
	parts := make([]string, 0, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		parts = append(parts, fmt.Sprintf(`%s="%s"`, kv[i], escapeLabel(kv[i+1]))) //nolint:gocritic // escapeLabel applies Prometheus escaping; %q would use Go escaping
	}
	return "{" + strings.Join(parts, ",") + "}"
}

var labelEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)

func escapeLabel(s string) string { return labelEscaper.Replace(s) }

func formatFloat(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func ts(t *time.Time) float64 {
	if t == nil {
		return 0
	}
	return float64(t.UnixMilli()) / 1000
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// metricsSnapshot is the server state /metrics shows, copied under
// Server.mu.
type metricsSnapshot struct {
	status Status
	runs   map[string]uint64
	builds map[string]uint64
	reqs   map[string]uint64
	durs   map[string]durationHist
	last   *app.FetchResult
	events eventStats
}

// snapshot copies the state /metrics shows under the lock.
func (s *Server) snapshot() metricsSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	ms := s.metrics
	ms.init()
	snap := metricsSnapshot{
		status: s.status,
		runs:   maps.Clone(ms.fetchRuns),
		builds: maps.Clone(ms.builds),
		reqs:   maps.Clone(ms.requests),
		durs:   make(map[string]durationHist, len(ms.durations)),
		last:   ms.lastFetch,
		events: ms.events,
	}
	for k, v := range ms.durations {
		snap.durs[k] = *v
	}
	return snap
}

// WriteMetrics writes all metrics in the Prometheus text format.
func (s *Server) WriteMetrics(w io.Writer) {
	snap := s.snapshot()
	m := &metricWriter{w: w, seen: map[string]bool{}}
	s.writeServerMetrics(m, snap.status)
	writeCounterMetrics(m, snap)
	s.writeConnectionMetrics(m)
	if snap.last != nil {
		writeLastFetchMetrics(m, snap.last)
	}
	// Source health from the status fields in the source files - also
	// right when another process (CI) does the fetching.
	if configs, err := config.Load(s.Instance.SourcesDir()); err == nil {
		writeSourceHealthMetrics(m, configs)
	}
	writeRuntimeMetrics(m)
	if snap.events.loaded {
		writeEventMetrics(m, snap.events)
	}
}

// writeServerMetrics writes the build information, whether the site is
// served, and the times of the fetch runs and builds.
func (s *Server) writeServerMetrics(m *metricWriter, st Status) {
	m.head("openlitfass_info", "gauge", "Version and instance name of this openLitfass server (always 1).")
	m.val("openlitfass_info", []string{"version", settings.Version, "instance_name", s.Instance.Config.Name}, 1)

	m.head("openlitfass_up", "gauge", "1 if the site is being served.")
	up := 0.0
	if s.current.Load() != nil {
		up = 1
	}
	m.val("openlitfass_up", nil, up)

	m.head("openlitfass_fetch_interval_seconds", "gauge", "Configured fetch interval (0 = serve only).")
	m.val("openlitfass_fetch_interval_seconds", nil, s.Interval.Seconds())

	m.head("openlitfass_last_fetch_timestamp_seconds", "gauge", "Unix time of the last fetch run (0 = none yet).")
	m.val("openlitfass_last_fetch_timestamp_seconds", nil, ts(st.LastFetch))
	m.head("openlitfass_next_fetch_timestamp_seconds", "gauge", "Unix time of the next scheduled fetch run (0 = none).")
	m.val("openlitfass_next_fetch_timestamp_seconds", nil, ts(st.NextFetch))
	m.head("openlitfass_last_build_timestamp_seconds", "gauge", "Unix time of the last successful site build.")
	m.val("openlitfass_last_build_timestamp_seconds", nil, ts(st.LastBuild))
}

// writeCounterMetrics writes the fetch run, build and request counters and
// the request duration histogram.
func writeCounterMetrics(m *metricWriter, snap metricsSnapshot) {
	m.head("openlitfass_fetch_runs_total", "counter", "Fetch runs since start, by result (ok, partial = some sources failed, failed, nothing = no sources, error).")
	for _, r := range []string{"ok", "partial", "failed", "nothing", "error"} {
		m.val("openlitfass_fetch_runs_total", []string{"result", r}, float64(snap.runs[r]))
	}
	m.head("openlitfass_builds_total", "counter", "Site builds since start, by result.")
	for _, r := range []string{"ok", "failed"} {
		m.val("openlitfass_builds_total", []string{"result", r}, float64(snap.builds[r]))
	}
	m.head("openlitfass_http_requests_total", "counter", "HTTP requests served, by status class.")
	for _, c := range []string{"2xx", "3xx", "4xx", "5xx"} {
		m.val("openlitfass_http_requests_total", []string{"code", c}, float64(snap.reqs[c]))
	}

	m.head("openlitfass_http_request_duration_seconds", "histogram", "HTTP request duration in seconds, by status class.")
	for _, c := range []string{"2xx", "3xx", "4xx", "5xx"} {
		snap.durs[c].write(m, c)
	}
}

// writeConnectionMetrics writes the state of the site's connection limit,
// if the listener has one.
func (s *Server) writeConnectionMetrics(m *metricWriter) {
	conns := s.conns.Load()
	if conns == nil {
		return
	}
	open, closedIdle, refused := conns.stats()
	m.head("openlitfass_http_connections", "gauge", "Open connections of the site's listener.")
	m.val("openlitfass_http_connections", nil, float64(open))
	m.head("openlitfass_http_connections_limit", "gauge", "Connections the site's listener holds open at a time (maxConnections).")
	m.val("openlitfass_http_connections_limit", nil, float64(conns.limit))
	m.head("openlitfass_http_idle_connections_closed_total", "counter", "Idle connections closed to make room for new ones at the connection limit.")
	m.val("openlitfass_http_idle_connections_closed_total", nil, float64(closedIdle))
	m.head("openlitfass_http_connections_refused_total", "counter", "Connections turned away with a 503 because their client address held maxConnectionsPerClient connections while the listener was crowded.")
	m.val("openlitfass_http_connections_refused_total", nil, float64(refused))
}

// writeLastFetchMetrics writes the outcome of the last fetch run, per
// source.
func writeLastFetchMetrics(m *metricWriter, last *app.FetchResult) {
	m.head("openlitfass_fetch_duration_seconds", "gauge", "Duration of the last fetch run.")
	m.val("openlitfass_fetch_duration_seconds", nil, last.Duration.Seconds())
	for _, r := range last.PerSource {
		m.head("openlitfass_source_fetch_duration_seconds", "gauge", "Duration of the source's last fetch.")
		m.val("openlitfass_source_fetch_duration_seconds", []string{"source", r.Name}, r.Duration.Seconds())
	}
	for _, r := range last.PerSource {
		m.head("openlitfass_source_fetched_events", "gauge", "Events returned by the source in the last fetch run (before merging).")
		m.val("openlitfass_source_fetched_events", []string{"source", r.Name}, float64(r.Events))
	}
	for _, r := range last.PerSource {
		m.head("openlitfass_source_carried_events", "gauge", "Events kept from the previous run because the source failed.")
		m.val("openlitfass_source_carried_events", []string{"source", r.Name}, float64(r.Carried))
	}
	for _, r := range last.PerSource {
		m.head("openlitfass_source_http_cache_hits", "gauge", "Responses of the source's last fetch that the server confirmed unchanged (304), served from the HTTP cache.")
		m.val("openlitfass_source_http_cache_hits", []string{"source", r.Name}, float64(r.CacheHits))
	}
	for _, r := range last.PerSource {
		writeBlockedMetrics(m, r)
	}
}

// writeBlockedMetrics writes openlitfass_source_blocked of one source, one
// series per reason.
func writeBlockedMetrics(m *metricWriter, r app.SourceRun) {
	for _, reason := range blockReasons {
		blocked := 0.0
		if r.Blocked == reason {
			blocked = 1
		}
		m.head("openlitfass_source_blocked", "gauge", "1 if a publisher signal stopped the source in the last fetch run (reason: robots = robots.txt, tdm = TDM reservation, noindex = noindex/noarchive, auth = 401/403, rate-limit = 429 or 503 with Retry-After).")
		m.val("openlitfass_source_blocked", []string{"source", r.Name, "reason", reason}, blocked)
	}
}

// writeSourceHealthMetrics writes the health of the enabled sources from
// the status fields of their source files.
func writeSourceHealthMetrics(m *metricWriter, configs []config.SourceConfig) {
	for _, c := range configs {
		if c.Disabled {
			continue
		}
		upv := 0.0
		if c.Status != nil && c.Status.LastError == "" && c.Status.LastSuccess != "" {
			upv = 1
		}
		m.head("openlitfass_source_up", "gauge", "1 if the source's last fetch succeeded (from its status field).")
		m.val("openlitfass_source_up", []string{"source", c.Name}, upv)
	}
	for _, c := range configs {
		if c.Disabled || c.Status == nil {
			continue
		}
		if t, err := time.Parse(time.RFC3339, c.Status.LastSuccess); err == nil {
			m.head("openlitfass_source_last_success_timestamp_seconds", "gauge", "Unix time of the source's last successful fetch.")
			m.val("openlitfass_source_last_success_timestamp_seconds", []string{"source", c.Name}, float64(t.Unix()))
		}
	}
}

// writeEventMetrics writes the counts of the published events.
func writeEventMetrics(m *metricWriter, ev eventStats) {
	m.head("openlitfass_events", "gauge", "Events currently published (data/events.json).")
	m.val("openlitfass_events", nil, float64(ev.total))
	m.head("openlitfass_events_cancelled", "gauge", "Published events flagged as cancelled.")
	m.val("openlitfass_events_cancelled", nil, float64(ev.cancelled))
	m.head("openlitfass_events_merged", "gauge", "Published events reported by more than one source.")
	m.val("openlitfass_events_merged", nil, float64(ev.merged))
	m.head("openlitfass_events_by_source", "gauge", "Published events by the source of the shown version.")
	for _, k := range sortedKeys(ev.bySource) {
		m.val("openlitfass_events_by_source", []string{"source", k}, float64(ev.bySource[k]))
	}
	m.head("openlitfass_events_by_category", "gauge", "Published events by category.")
	for _, k := range sortedKeys(ev.byCategory) {
		m.val("openlitfass_events_by_category", []string{"category", k}, float64(ev.byCategory[k]))
	}
}

// metricsHandler serves /metrics.
func (s *Server) metricsHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		s.WriteMetrics(w)
	}
}

// statusRecorder captures the response code for the request counter.
type statusRecorder struct {
	http.ResponseWriter
	code int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.code = code
	r.ResponseWriter.WriteHeader(code)
}

// countRequests wraps h and counts responses by status class.
func (s *Server) countRequests(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, code: http.StatusOK}
		h.ServeHTTP(rec, r)
		class := fmt.Sprintf("%dxx", rec.code/100)
		s.mu.Lock()
		s.metrics.init()
		s.metrics.requests[class]++
		s.metrics.observeDuration(class, time.Since(start))
		s.mu.Unlock()
	})
}

// durationBuckets are the upper bounds (seconds) of the request duration
// histogram; the +Inf bucket is implicit. Fixed so series stay comparable.
var durationBuckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

// durationHist is a Prometheus histogram: counts[i] holds the observations
// in bucket i only (not cumulative); the last slot is +Inf.
type durationHist struct {
	counts [12]uint64 // len(durationBuckets)+1
	sum    float64
	count  uint64
}

func (m *metricsState) observeDuration(class string, d time.Duration) {
	h := m.durations[class]
	if h == nil {
		h = &durationHist{}
		m.durations[class] = h
	}
	sec := d.Seconds()
	i := sort.SearchFloat64s(durationBuckets, sec) // first bound >= sec
	h.counts[i]++
	h.sum += sec
	h.count++
}

// write emits the cumulative buckets, sum and count for one status class.
func (h durationHist) write(m *metricWriter, class string) {
	const name = "openlitfass_http_request_duration_seconds"
	var cum uint64
	for i, le := range durationBuckets {
		cum += h.counts[i]
		m.val(name+"_bucket", []string{"code", class, "le", formatFloat(le)}, float64(cum))
	}
	m.val(name+"_bucket", []string{"code", class, "le", "+Inf"}, float64(h.count))
	m.val(name+"_sum", []string{"code", class}, h.sum)
	m.val(name+"_count", []string{"code", class}, float64(h.count))
}
