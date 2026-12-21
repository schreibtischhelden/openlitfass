package app

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
	if err := s.Rebuild(); err != nil {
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
		`openlitfass_info{version="dev",instance="test.events"} 1`,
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
		if err := s.Rebuild(); err != nil {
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
