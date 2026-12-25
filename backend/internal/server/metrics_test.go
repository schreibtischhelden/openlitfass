package server

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openlitfass/backend/internal/app"
	"openlitfass/backend/internal/httpfetch"
	"openlitfass/backend/internal/settings"
)

func TestMetrics(t *testing.T) {
	inst, web := testInstance(t)
	// Two events, one cancelled, one merged from two sources.
	if err := os.WriteFile(inst.EventsOutput(), []byte(`{"events":[
	  {"id":"a","title":"A","date":"2030-01-01","category":"Kultur","source":"brot","sources":["brot","agg"],"price":{"free":true}},
	  {"id":"b","title":"B \"x\"","date":"2030-01-02","category":"Sport","source":"fz","cancelled":true,"price":{"free":true}}
	]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(inst.SourcesDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(inst.SourcesDir(), "brot.json"), []byte(`{"type":"json","status":{"lastSuccess":"2030-01-01T10:00:00Z"}}`), 0o644)
	os.WriteFile(filepath.Join(inst.SourcesDir(), "fz.json"), []byte(`{"type":"wcs","status":{"lastSuccess":"2029-12-31T10:00:00Z","lastError":"timeout"}}`), 0o644)

	s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public")}
	if err := s.Rebuild(t.Context()); err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	get(t, h, "/")
	get(t, h, "/nope")

	r := get(t, s.MetricsHandler(), "/metrics")
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/plain; version=0.0.4") {
		t.Errorf("Content-Type = %q", ct)
	}
	body, _ := io.ReadAll(r.Body)
	out := string(body)
	for _, want := range []string{
		`openlitfass_info{version="dev",instance_name="test.events"} 1`,
		"openlitfass_up 1",
		"openlitfass_events 2",
		"openlitfass_events_cancelled 1",
		"openlitfass_events_merged 1",
		`openlitfass_events_by_source{source="brot"} 1`,
		`openlitfass_events_by_category{category="Sport"} 1`,
		`openlitfass_source_up{source="brot"} 1`,
		`openlitfass_source_up{source="fz"} 0`,
		`openlitfass_source_last_success_timestamp_seconds{source="brot"} 1893492000`,
		`openlitfass_builds_total{result="ok"} 1`,
		`openlitfass_http_requests_total{code="2xx"} 1`,
		`openlitfass_http_requests_total{code="4xx"} 1`,
		"# TYPE openlitfass_fetch_runs_total counter",
	} {
		if !strings.Contains(out, want+"\n") {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	// Every non-comment line is "name{labels} value".
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		if f := strings.Fields(line); len(f) < 2 {
			t.Errorf("malformed line %q", line)
		}
	}
	// The status now knows the event count even without fetching.
	if st := s.Status(); st.Events != 2 {
		t.Errorf("status events = %d, want 2", st.Events)
	}
}

func TestMetricsAreNeverOnTheSite(t *testing.T) {
	for _, metricsAddr := range []string{"", ":0"} {
		// Arrange
		inst, web := testInstance(t)
		s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public"), MetricsAddr: metricsAddr}
		if err := s.Rebuild(t.Context()); err != nil {
			t.Fatal(err)
		}

		// Act
		r := get(t, s.Handler(), "/metrics")
		body, _ := io.ReadAll(r.Body)

		// Assert
		if r.StatusCode != http.StatusNotFound || strings.Contains(string(body), "openlitfass_") {
			t.Errorf("MetricsAddr %q: /metrics on the site = %d %s, want 404", metricsAddr, r.StatusCode, body)
		}
	}
}

func TestEscapeLabel(t *testing.T) {
	if got := labelString([]string{"t", "a\"b\\c\nd"}); got != `{t="a\"b\\c\nd"}` {
		t.Errorf("got %s", got)
	}
}

func TestMetricsReportBlockedSources(t *testing.T) {
	// Arrange
	inst, web := testInstance(t)
	s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public"), FetchSettings: settings.Fetch{HTTPCache: true, AllowPrivateAddresses: true}}
	s.metrics.lastFetch = &app.FetchResult{PerSource: []app.SourceRun{
		{Name: "open"},
		{Name: "closed", Blocked: httpfetch.BlockRobots},
		{Name: "members", Blocked: httpfetch.BlockAuth},
		{Name: "busy", Blocked: httpfetch.BlockRateLimit},
	}}

	// Act
	var b strings.Builder
	s.WriteMetrics(&b)

	// Assert
	for _, want := range []string{
		`openlitfass_source_blocked{source="open",reason="robots"} 0`,
		`openlitfass_source_blocked{source="closed",reason="robots"} 1`,
		`openlitfass_source_blocked{source="closed",reason="tdm"} 0`,
		`openlitfass_source_blocked{source="members",reason="auth"} 1`,
		`openlitfass_source_blocked{source="members",reason="noindex"} 0`,
		`openlitfass_source_blocked{source="closed",reason="rate-limit"} 0`,
		`openlitfass_source_blocked{source="busy",reason="rate-limit"} 1`,
	} {
		if !strings.Contains(b.String(), want+"\n") {
			t.Errorf("missing %q in:\n%s", want, b.String())
		}
	}
}

func TestMetricsReportHTTPCacheHits(t *testing.T) {
	// Arrange
	inst, web := testInstance(t)
	s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public"), FetchSettings: settings.Fetch{HTTPCache: true, AllowPrivateAddresses: true}}
	s.metrics.lastFetch = &app.FetchResult{PerSource: []app.SourceRun{{Name: "feed", CacheHits: 3}}}

	// Act
	var b strings.Builder
	s.WriteMetrics(&b)

	// Assert
	if want := `openlitfass_source_http_cache_hits{source="feed"} 3`; !strings.Contains(b.String(), want+"\n") {
		t.Errorf("missing %q in:\n%s", want, b.String())
	}
}

func TestMetricsRequestDurationHistogram(t *testing.T) {
	// Arrange
	inst, web := testInstance(t)
	s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public")}
	s.metrics.init()
	s.metrics.observeDuration("2xx", 3*time.Millisecond)
	s.metrics.observeDuration("2xx", 10*time.Millisecond) // on a bound: counts in le=0.01
	s.metrics.observeDuration("2xx", 20*time.Second)      // only +Inf
	s.metrics.observeDuration("5xx", 600*time.Millisecond)
	if len(durationHist{}.counts) != len(durationBuckets)+1 {
		t.Fatal("durationHist.counts does not match durationBuckets")
	}

	// Act
	var b strings.Builder
	s.WriteMetrics(&b)
	out := b.String()

	// Assert
	for _, want := range []string{
		"# TYPE openlitfass_http_request_duration_seconds histogram",
		`openlitfass_http_request_duration_seconds_bucket{code="2xx",le="0.005"} 1`,
		`openlitfass_http_request_duration_seconds_bucket{code="2xx",le="0.01"} 2`,
		`openlitfass_http_request_duration_seconds_bucket{code="2xx",le="10"} 2`,
		`openlitfass_http_request_duration_seconds_bucket{code="2xx",le="+Inf"} 3`,
		`openlitfass_http_request_duration_seconds_sum{code="2xx"} 20.013`,
		`openlitfass_http_request_duration_seconds_count{code="2xx"} 3`,
		`openlitfass_http_request_duration_seconds_bucket{code="5xx",le="0.5"} 0`,
		`openlitfass_http_request_duration_seconds_bucket{code="5xx",le="1"} 1`,
		`openlitfass_http_request_duration_seconds_count{code="3xx"} 0`,
	} {
		if !strings.Contains(out, want+"\n") {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if n := strings.Count(out, "# TYPE openlitfass_http_request_duration_seconds "); n != 1 {
		t.Errorf("TYPE lines = %d, want 1", n)
	}
}

func TestMetricsRuntimeSeries(t *testing.T) {
	// Arrange
	inst, web := testInstance(t)
	s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public")}

	// Act
	var b strings.Builder
	s.WriteMetrics(&b)
	out := b.String()

	// Assert: every series has its type and a sample.
	for _, rs := range runtimeSeriesList {
		if !strings.Contains(out, "# TYPE "+rs.name+" "+rs.typ+"\n") {
			t.Errorf("missing TYPE line for %s %s", rs.name, rs.typ)
		}
		if !strings.Contains(out, "\n"+rs.name+" ") {
			t.Errorf("missing sample for %s", rs.name)
		}
	}
	if strings.Contains(out, "\nopenlitfass_go_goroutines 0\n") {
		t.Error("goroutines = 0")
	}
}
