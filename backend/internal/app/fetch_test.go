package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/sources"
)

func TestFetchDropsSourceBlockedByRobotsTxt(t *testing.T) {
	// Arrange: "open" may be fetched, "closed" is disallowed by robots.txt
	// and has an upcoming event from an earlier run.
	inst, _ := testInstance(t)
	future := time.Now().AddDate(0, 0, 3).Format("2006-01-02")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			fmt.Fprint(w, "User-agent: openLitfass\nDisallow: /closed\n")
		case "/.well-known/tdmrep.json":
			http.NotFound(w, r)
		case "/open":
			fmt.Fprintf(w, `[{"id":"o1","title":"Open","start":"%s 10:00"}]`, future)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	if err := os.MkdirAll(inst.SourcesDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"open", "closed"} {
		cfg := fmt.Sprintf(`{"type":"json","url":%q,"mapping":{"sourceId":{"path":"id"},"title":{"path":"title"},"start":{"path":"start","format":"2006-01-02 15:04"}}}`, srv.URL+"/"+name)
		if err := os.WriteFile(filepath.Join(inst.SourcesDir(), name+".json"), []byte(cfg), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(inst.CategoryRegistry(), []byte(`{"fallback":"Sonstiges","categories":[{"name":"Sonstiges","icon":["M0 0"]}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	prev := fmt.Sprintf(`{"events":[{"id":"c1","title":"Closed","date":%q,"source":"closed","price":{"free":true}}]}`, future)
	if err := os.WriteFile(inst.EventsOutput(), []byte(prev), 0o644); err != nil {
		t.Fatal(err)
	}

	// Act
	res, err := Fetch(context.Background(), inst)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	var closed *SourceRun
	for i := range res.PerSource {
		if res.PerSource[i].Name == "closed" {
			closed = &res.PerSource[i]
		}
	}
	if closed == nil || closed.Blocked != sources.BlockRobots || closed.Carried != 0 {
		t.Fatalf("closed run = %+v, want blocked by robots with nothing carried", closed)
	}
	out, _ := os.ReadFile(inst.EventsOutput())
	if strings.Contains(string(out), `"Closed"`) || !strings.Contains(string(out), `"Open"`) {
		t.Errorf("events.json should hold only the open source's event:\n%s", out)
	}
	status, _ := os.ReadFile(filepath.Join(inst.SourcesDir(), "closed.json"))
	if !strings.Contains(string(status), "robots.txt") {
		t.Errorf("closed.json status should name robots.txt:\n%s", status)
	}
}

func TestFetchKeepsEventsOfRateLimitedSource(t *testing.T) {
	// Arrange: "busy" answers 429 and has an upcoming event from an earlier
	// run; "open" on another server still works.
	inst, _ := testInstance(t)
	future := time.Now().AddDate(0, 0, 3).Format("2006-01-02")
	busy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer busy.Close()
	open := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `[{"id":"o1","title":"Open","start":"%s 10:00"}]`, future)
	}))
	defer open.Close()
	if err := os.MkdirAll(inst.SourcesDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, url := range map[string]string{"busy": busy.URL + "/events", "open": open.URL + "/events"} {
		cfg := fmt.Sprintf(`{"type":"json","url":%q,"mapping":{"sourceId":{"path":"id"},"title":{"path":"title"},"start":{"path":"start","format":"2006-01-02 15:04"}}}`, url)
		if err := os.WriteFile(filepath.Join(inst.SourcesDir(), name+".json"), []byte(cfg), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(inst.CategoryRegistry(), []byte(`{"fallback":"Sonstiges","categories":[{"name":"Sonstiges","icon":["M0 0"]}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	prev := fmt.Sprintf(`{"events":[{"id":"b1","title":"Busy","date":%q,"source":"busy","price":{"free":true}}]}`, future)
	if err := os.WriteFile(inst.EventsOutput(), []byte(prev), 0o644); err != nil {
		t.Fatal(err)
	}

	// Act
	res, err := Fetch(context.Background(), inst)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	var run *SourceRun
	for i := range res.PerSource {
		if res.PerSource[i].Name == "busy" {
			run = &res.PerSource[i]
		}
	}
	if run == nil || run.Blocked != sources.BlockRateLimit || run.Carried != 1 {
		t.Fatalf("busy run = %+v, want rate-limited with its event carried over", run)
	}
	out, _ := os.ReadFile(inst.EventsOutput())
	if !strings.Contains(string(out), `"Busy"`) || !strings.Contains(string(out), `"Open"`) {
		t.Errorf("events.json should hold both events:\n%s", out)
	}
}

func TestMetricsReportBlockedSources(t *testing.T) {
	// Arrange
	inst, web := testInstance(t)
	s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public")}
	s.metrics.lastFetch = &FetchResult{PerSource: []SourceRun{
		{Name: "open"},
		{Name: "closed", Blocked: sources.BlockRobots},
		{Name: "members", Blocked: sources.BlockAuth},
		{Name: "busy", Blocked: sources.BlockRateLimit},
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

// writeJSONSource configures one json source named name for url.
func writeJSONSource(t *testing.T, inst instance.Instance, name, url string) {
	t.Helper()
	if err := os.MkdirAll(inst.SourcesDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := fmt.Sprintf(`{"type":"json","url":%q,"mapping":{"sourceId":{"path":"id"},"title":{"path":"title"},"start":{"path":"start","format":"2006-01-02 15:04"}}}`, url)
	if err := os.WriteFile(filepath.Join(inst.SourcesDir(), name+".json"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(inst.CategoryRegistry(), []byte(`{"fallback":"Sonstiges","categories":[{"name":"Sonstiges","icon":["M0 0"]}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFetchServesUnchangedSourceFromHTTPCache(t *testing.T) {
	// Arrange: a feed with an ETag; the second run gets 304.
	t.Setenv(EnvHTTPCache, "")
	inst, web := testInstance(t)
	future := time.Now().AddDate(0, 0, 3).Format("2006-01-02")
	body := fmt.Sprintf(`[{"id":"e1","title":"Cached","start":"%s 10:00"}]`, future)
	notModified := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("ETag", `"e1"`)
		if r.Header.Get("If-None-Match") == `"e1"` {
			notModified++
			w.WriteHeader(http.StatusNotModified)
			return
		}
		fmt.Fprint(w, body)
	}))
	defer srv.Close()
	writeJSONSource(t, inst, "feed", srv.URL+"/events")
	if _, err := Fetch(context.Background(), inst); err != nil {
		t.Fatal(err)
	}

	// Act
	res, err := Fetch(context.Background(), inst)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if notModified != 1 || len(res.PerSource) == 0 || res.PerSource[0].CacheHits != 1 || res.PerSource[0].Events != 1 {
		t.Fatalf("304s = %d, run = %+v; want one 304 counted as a cache hit with the event", notModified, res.PerSource)
	}
	if entries, _ := os.ReadDir(inst.HTTPCacheDir()); len(entries) != 1 {
		t.Errorf("cache/http holds %d file(s), want 1", len(entries))
	}
	out := filepath.Join(t.TempDir(), "public")
	if err := BuildSite(inst, web, out, SiteOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "cache")); !os.IsNotExist(err) {
		t.Errorf("the built site contains cache/ (stat: %v)", err)
	}
}

func TestHTTPCacheSwitch(t *testing.T) {
	on, off := true, false
	tests := []struct {
		name     string
		env      string
		instance *bool
		want     bool
	}{
		{"default", "", nil, true},
		{"instance.json off", "", &off, false},
		{"environment off", "false", nil, false},
		{"environment overrides instance.json", "false", &on, false},
		{"environment on overrides instance.json off", "true", &off, true},
		{"invalid environment falls back to instance.json", "maybe", &off, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			t.Setenv(EnvHTTPCache, tt.env)
			cfg := instance.Config{HTTPCache: tt.instance}

			// Act
			got := httpCacheEnabled(cfg)

			// Assert
			if got != tt.want {
				t.Errorf("httpCacheEnabled = %t, want %t", got, tt.want)
			}
		})
	}
}

func TestFetchWithHTTPCacheOffWritesNoCache(t *testing.T) {
	// Arrange
	t.Setenv(EnvHTTPCache, "false")
	inst, _ := testInstance(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("ETag", `"x"`)
		fmt.Fprint(w, `[]`)
	}))
	defer srv.Close()
	writeJSONSource(t, inst, "feed", srv.URL+"/events")

	// Act
	if _, err := Fetch(context.Background(), inst); err != nil {
		t.Fatal(err)
	}

	// Assert
	if _, err := os.Stat(inst.Path("cache")); !os.IsNotExist(err) {
		t.Errorf("cache/ exists with OL_HTTP_CACHE=false (stat: %v)", err)
	}
}

func TestMetricsReportHTTPCacheHits(t *testing.T) {
	// Arrange
	inst, web := testInstance(t)
	s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public")}
	s.metrics.lastFetch = &FetchResult{PerSource: []SourceRun{{Name: "feed", CacheHits: 3}}}

	// Act
	var b strings.Builder
	s.WriteMetrics(&b)

	// Assert
	if want := `openlitfass_source_http_cache_hits{source="feed"} 3`; !strings.Contains(b.String(), want+"\n") {
		t.Errorf("missing %q in:\n%s", want, b.String())
	}
}
