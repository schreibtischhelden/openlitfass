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
		{Name: "busy", Blocked: sources.BlockRateLimit},
	}}

	// Act
	var b strings.Builder
	s.WriteMetrics(&b)

	// Assert
	for _, want := range []string{
		`openlitfass_source_blocked{source="open",reason="robots"} 0`,
		`openlitfass_source_blocked{source="closed",reason="robots"} 1`,
		`openlitfass_source_blocked{source="closed",reason="rate-limit"} 0`,
		`openlitfass_source_blocked{source="busy",reason="rate-limit"} 1`,
	} {
		if !strings.Contains(b.String(), want+"\n") {
			t.Errorf("missing %q in:\n%s", want, b.String())
		}
	}
}
