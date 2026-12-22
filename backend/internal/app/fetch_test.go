package app

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode"

	"openlitfass/backend/internal/httpfetch"
	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/settings"
	"openlitfass/backend/internal/site"
	"openlitfass/backend/internal/sources"
)

func TestFetchDropsSourceBlockedByRobotsTxt(t *testing.T) {
	t.Parallel()
	// Arrange: "open" may be fetched, "closed" is disallowed by robots.txt
	// and has an upcoming event from an earlier run.
	inst, _ := testInstance(t)
	future := testNow.AddDate(0, 0, 3).Format("2006-01-02")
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
	res, err := Fetch(context.Background(), httpfetch.New(), inst, settings.FetchSettings{HTTPCache: true, AllowPrivateAddresses: true}, fixedNow, nil)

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
	if closed == nil || closed.Blocked != httpfetch.BlockRobots || closed.Carried != 0 {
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
	t.Parallel()
	// Arrange: "busy" answers 429 and has an upcoming event from an earlier
	// run; "open" on another server still works.
	inst, _ := testInstance(t)
	future := testNow.AddDate(0, 0, 3).Format("2006-01-02")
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
	res, err := Fetch(context.Background(), httpfetch.New(), inst, settings.FetchSettings{HTTPCache: true, AllowPrivateAddresses: true}, fixedNow, nil)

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
	if run == nil || run.Blocked != httpfetch.BlockRateLimit || run.Carried != 1 {
		t.Fatalf("busy run = %+v, want rate-limited with its event carried over", run)
	}
	out, _ := os.ReadFile(inst.EventsOutput())
	if !strings.Contains(string(out), `"Busy"`) || !strings.Contains(string(out), `"Open"`) {
		t.Errorf("events.json should hold both events:\n%s", out)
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
	t.Parallel()
	// Arrange: a feed with an ETag; the second run gets 304.
	inst, web := testInstance(t)
	future := testNow.AddDate(0, 0, 3).Format("2006-01-02")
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
	if _, err := Fetch(context.Background(), httpfetch.New(), inst, settings.FetchSettings{HTTPCache: true, AllowPrivateAddresses: true}, fixedNow, nil); err != nil {
		t.Fatal(err)
	}

	// Act
	res, err := Fetch(context.Background(), httpfetch.New(), inst, settings.FetchSettings{HTTPCache: true, AllowPrivateAddresses: true}, fixedNow, nil)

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
	if err := site.BuildSite(inst, web, out, settings.SiteOptions{}, fixedNow, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "cache")); !os.IsNotExist(err) {
		t.Errorf("the built site contains cache/ (stat: %v)", err)
	}
}

func TestFetchWithHTTPCacheOffWritesNoCache(t *testing.T) {
	t.Parallel()
	// Arrange
	inst, _ := testInstance(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("ETag", `"x"`)
		fmt.Fprint(w, `[]`)
	}))
	defer srv.Close()
	writeJSONSource(t, inst, "feed", srv.URL+"/events")

	// Act
	if _, err := Fetch(context.Background(), httpfetch.New(), inst, settings.FetchSettings{HTTPCache: false, AllowPrivateAddresses: true}, fixedNow, nil); err != nil {
		t.Fatal(err)
	}

	// Assert
	if _, err := os.Stat(inst.Path("cache")); !os.IsNotExist(err) {
		t.Errorf("cache/ exists with the HTTP cache off (stat: %v)", err)
	}
}

func TestFetchRefusesPrivateAddressByDefault(t *testing.T) {
	t.Parallel()
	// Arrange: a source on loopback with an upcoming event from an earlier
	// run; the settings leave AllowPrivateAddresses at its default.
	inst, _ := testInstance(t)
	future := testNow.AddDate(0, 0, 3).Format("2006-01-02")
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requests.Add(1)
	}))
	defer srv.Close()
	if err := os.MkdirAll(inst.SourcesDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := fmt.Sprintf(`{"type":"json","url":%q,"mapping":{"sourceId":{"path":"id"},"title":{"path":"title"},"start":{"path":"start","format":"2006-01-02 15:04"}}}`, srv.URL+"/internal")
	if err := os.WriteFile(filepath.Join(inst.SourcesDir(), "internal.json"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(inst.CategoryRegistry(), []byte(`{"fallback":"Sonstiges","categories":[{"name":"Sonstiges","icon":["M0 0"]}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	prev := fmt.Sprintf(`{"events":[{"id":"i1","title":"Earlier","date":%q,"source":"internal","price":{"free":true}}]}`, future)
	if err := os.WriteFile(inst.EventsOutput(), []byte(prev), 0o644); err != nil {
		t.Fatal(err)
	}

	// Act
	res, err := Fetch(context.Background(), httpfetch.New(), inst, settings.FetchSettings{HTTPCache: true}, fixedNow, nil)

	// Assert: an ordinary failure - no request, no opt-out, earlier events kept.
	if err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 0 {
		t.Errorf("the loopback server got %d requests, want none", requests.Load())
	}
	var run *SourceRun
	for i := range res.PerSource {
		if res.PerSource[i].Name == "internal" {
			run = &res.PerSource[i]
		}
	}
	if run == nil || run.Err == nil || run.Blocked != "" {
		t.Fatalf("internal run = %+v, want a failure that is not a block", run)
	}
	if out, _ := os.ReadFile(inst.EventsOutput()); !strings.Contains(string(out), `"Earlier"`) {
		t.Errorf("events.json should still hold the earlier event:\n%s", out)
	}
	status, _ := os.ReadFile(filepath.Join(inst.SourcesDir(), "internal.json"))
	if !strings.Contains(string(status), "127.0.0.1") || !strings.Contains(string(status), "allowPrivateAddresses") {
		t.Errorf("internal.json status should name the address and the setting:\n%s", status)
	}
}

//nolint:gocognit // existing code over the size and complexity limits, reduced on its next change (#238)
func TestFetchKeepsRunningWhenASourceIsOverItsLimits(t *testing.T) {
	t.Parallel()
	// Arrange: with 5 events per source, "flood" answers with more than the
	// 50 items a source may deliver and has an upcoming event from an
	// earlier run; "many" has 8 valid events; "open" is an ordinary source.
	inst, _ := testInstance(t)
	future := testNow.AddDate(0, 0, 3).Format("2006-01-02")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/flood":
			fmt.Fprint(w, "["+strings.Repeat("{},", 60)+"{}]")
		case "/many":
			fmt.Fprint(w, "[")
			for i := 0; i < 8; i++ {
				fmt.Fprintf(w, `{"id":"m%d","title":"Many %d","start":"%s 1%d:00"},`, i, i, future, i)
			}
			fmt.Fprint(w, "{}]")
		case "/open":
			fmt.Fprintf(w, `[{"id":"o1","title":"Open","start":"%s 10:00"}]`, future)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	if err := os.MkdirAll(inst.SourcesDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"flood", "many", "open"} {
		cfg := fmt.Sprintf(`{"type":"json","url":%q,"mapping":{"sourceId":{"path":"id"},"title":{"path":"title"},"start":{"path":"start","format":"2006-01-02 15:04"}}}`, srv.URL+"/"+name)
		if err := os.WriteFile(filepath.Join(inst.SourcesDir(), name+".json"), []byte(cfg), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(inst.CategoryRegistry(), []byte(`{"fallback":"Sonstiges","categories":[{"name":"Sonstiges","icon":["M0 0"]}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	prev := fmt.Sprintf(`{"events":[{"id":"f1","title":"Flood before","date":%q,"source":"flood","price":{"free":true}}]}`, future)
	if err := os.WriteFile(inst.EventsOutput(), []byte(prev), 0o644); err != nil {
		t.Fatal(err)
	}

	// Act
	res, err := Fetch(context.Background(), httpfetch.New(), inst, settings.FetchSettings{AllowPrivateAddresses: true, MaxEventsPerSource: 5}, fixedNow, nil)

	// Assert: the flooding source failed and keeps its previous event, the
	// large one is cut to 5 events, the ordinary one is complete.
	if err != nil {
		t.Fatal(err)
	}
	runs := map[string]SourceRun{}
	for _, r := range res.PerSource {
		runs[r.Name] = r
	}
	if r := runs["flood"]; r.Err == nil || !strings.Contains(r.Err.Error(), "more than 50 items") || r.Carried != 1 {
		t.Errorf("flood run = %+v, want the item limit error and one carried event", r)
	}
	if r := runs["many"]; r.Err != nil || r.Events != 5 {
		t.Errorf("many run = %+v, want 5 events", r)
	}
	if r := runs["open"]; r.Err != nil || r.Events != 1 {
		t.Errorf("open run = %+v, want 1 event", r)
	}
	if !res.Written || res.Events != 7 {
		t.Errorf("written %t with %d events, want 7 (5 + 1 + 1 carried)", res.Written, res.Events)
	}
}

func TestFetchPrunesHTTPCacheAfterARunThatEndsAtTheTimeLimit(t *testing.T) {
	// Arrange: "a-feed" is cached, "z-hang" never answers, so the run ends
	// at its time limit. The cache already holds two entries of earlier
	// runs; together with the feed they exceed the 1 MiB limit.
	inst, _ := testInstance(t)
	future := testNow.AddDate(0, 0, 3).Format("2006-01-02")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/feed":
			w.Header().Set("ETag", `"f1"`)
			fmt.Fprintf(w, `[{"id":"f1","title":"Feed","start":"%s 10:00"}]`, future)
		case "/hang":
			<-r.Context().Done()
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	writeJSONSource(t, inst, "a-feed", srv.URL+"/feed")
	writeJSONSource(t, inst, "z-hang", srv.URL+"/hang")
	if err := os.MkdirAll(inst.HTTPCacheDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, age := range map[string]time.Duration{"older": 2 * time.Hour, "newer": time.Hour} {
		path := filepath.Join(inst.HTTPCacheDir(), name+".entry")
		if err := os.WriteFile(path, make([]byte, 700<<10), 0o600); err != nil {
			t.Fatal(err)
		}
		mod := time.Now().Add(-age)
		if err := os.Chtimes(path, mod, mod); err != nil {
			t.Fatal(err)
		}
	}

	// Act
	res, err := Fetch(context.Background(), httpfetch.New(), inst, settings.FetchSettings{Timeout: time.Second, HTTPCache: true, HTTPCacheMaxMB: 1, AllowPrivateAddresses: true}, fixedNow, nil)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	runs := map[string]SourceRun{}
	for _, r := range res.PerSource {
		runs[r.Name] = r
	}
	if runs["a-feed"].Err != nil || runs["z-hang"].Err == nil {
		t.Fatalf("runs = %+v, want a-feed fetched and z-hang stopped by the time limit", res.PerSource)
	}
	if _, err := os.Stat(filepath.Join(inst.HTTPCacheDir(), "older.entry")); !os.IsNotExist(err) {
		t.Errorf("the oldest entry is still there (stat: %v), want it removed for the size limit", err)
	}
	if entries, _ := os.ReadDir(inst.HTTPCacheDir()); len(entries) != 2 {
		t.Errorf("cache/http holds %d file(s), want 2 (newer and the feed's)", len(entries))
	}
}

//nolint:funlen,gocognit // existing code over the size and complexity limits, reduced on its next change (#238)
func TestFetchHangingHostDoesNotStarveTheSourcesBehindIt(t *testing.T) {
	t.Parallel()
	// Arrange: the scenario of the denial-of-service test of 2026-12-06 -
	// four sources on a host that never answers, ahead of two healthy
	// sources on another host, and a run limit shorter than the hanging
	// sources' limits added up.
	inst, _ := testInstance(t)
	future := testNow.AddDate(0, 0, 3).Format("2006-01-02")
	var hungRequests atomic.Int32
	release := make(chan struct{})
	hung := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" || r.URL.Path == "/.well-known/tdmrep.json" {
			http.NotFound(w, r)
			return
		}
		hungRequests.Add(1)
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer hung.Close()
	defer close(release)
	healthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" || r.URL.Path == "/.well-known/tdmrep.json" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `[{"id":%q,"title":"Healthy %s","start":"%s 10:00"}]`, r.URL.Path, r.URL.Path, future)
	}))
	defer healthy.Close()
	if err := os.MkdirAll(inst.SourcesDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	urls := map[string]string{
		"a1": hung.URL + "/a1", "a2": hung.URL + "/a2", "a3": hung.URL + "/a3", "a4": hung.URL + "/a4",
		"z1": healthy.URL + "/z1", "z2": healthy.URL + "/z2",
	}
	for name, url := range urls {
		cfg := fmt.Sprintf(`{"type":"json","url":%q,"timeoutSeconds":1,"mapping":{"sourceId":{"path":"id"},"title":{"path":"title"},"start":{"path":"start","format":"2006-01-02 15:04"}}}`, url)
		if err := os.WriteFile(filepath.Join(inst.SourcesDir(), name+".json"), []byte(cfg), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(inst.CategoryRegistry(), []byte(`{"fallback":"Sonstiges","categories":[{"name":"Sonstiges","icon":["M0 0"]}]}`), 0o644); err != nil {
		t.Fatal(err)
	}

	// Act
	res, err := Fetch(context.Background(), httpfetch.New(), inst, settings.FetchSettings{Timeout: 3 * time.Second, HTTPCache: true, AllowPrivateAddresses: true}, fixedNow, nil)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"a1", "a2", "a3", "a4"}; fmt.Sprint(res.Failed) != fmt.Sprint(want) {
		t.Errorf("failed = %v, want %v", res.Failed, want)
	}
	if n := hungRequests.Load(); n != 1 {
		t.Errorf("the hanging host got %d requests, want 1: after a timeout its other sources are skipped", n)
	}
	for _, run := range res.PerSource {
		var skipped *sources.HostTimeoutError
		switch run.Name {
		case "a2", "a3", "a4":
			if !errors.As(run.Err, &skipped) || skipped.Source != "a1" {
				t.Errorf("%s: err = %v, want skipped after a1 timed out", run.Name, run.Err)
			}
		case "z1", "z2":
			if run.Err != nil || run.Events != 1 {
				t.Errorf("%s = %+v, want its event", run.Name, run)
			}
		}
	}
	out, _ := os.ReadFile(inst.EventsOutput())
	if !strings.Contains(string(out), "Healthy /z1") || !strings.Contains(string(out), "Healthy /z2") {
		t.Errorf("events.json should hold the healthy sources' events:\n%s", out)
	}
	status, _ := os.ReadFile(filepath.Join(inst.SourcesDir(), "a3.json"))
	if !strings.Contains(string(status), "skipped") {
		t.Errorf("a3.json status should record the skip:\n%s", status)
	}
}

//nolint:gocognit // existing code over the size and complexity limits, reduced on its next change (#238)
func TestFetchLogEscapesControlCharactersFromSourceServers(t *testing.T) {
	// Arrange: a server whose status line carries ESC and CR, for
	// robots.txt and for the source itself.
	inst, _ := testInstance(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				r := bufio.NewReader(c)
				for {
					line, err := r.ReadString('\n')
					if err != nil || line == "\r\n" {
						break
					}
				}
				_, _ = c.Write([]byte("HTTP/1.1 500 Oops\x1b[31m\rFAKE\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"))
			}(conn)
		}
	}()
	if err := os.MkdirAll(inst.SourcesDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := fmt.Sprintf(`{"type":"json","url":%q,"mapping":{"sourceId":{"path":"id"},"title":{"path":"title"},"start":{"path":"start","format":"2006-01-02 15:04"}}}`, "http://"+ln.Addr().String()+"/events")
	if err := os.WriteFile(filepath.Join(inst.SourcesDir(), "evil.json"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(inst.CategoryRegistry(), []byte(`{"fallback":"Sonstiges","categories":[{"name":"Sonstiges","icon":["M0 0"]}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	logger, logged := captureLog()

	// Act
	if _, err := Fetch(context.Background(), httpfetch.New(), inst, settings.FetchSettings{AllowPrivateAddresses: true}, fixedNow, logger); err != nil {
		t.Fatal(err)
	}

	// Assert
	got := logged.String()
	for _, line := range strings.Split(strings.TrimSuffix(got, "\n"), "\n") {
		if strings.ContainsFunc(line, unicode.IsControl) {
			t.Errorf("log line %q holds raw control characters", line)
		}
	}
	for _, want := range []string{`reason="answered 500 Oops�[31m�FAKE"`, `level=ERROR msg="source failed" source=evil `} {
		if !strings.Contains(got, want) {
			t.Errorf("log = %q, want %q", got, want)
		}
	}
	if !strings.Contains(got, `unexpected status 500 Oops�[31m�FAKE`) {
		t.Errorf("log = %q, want the status line with control characters replaced in the source error", got)
	}
}

func TestFetchWritesNothingWhenShutDown(t *testing.T) {
	// Arrange: "ok" answers, "hang" blocks until the shutdown.
	inst, _ := testInstance(t)
	future := testNow.AddDate(0, 0, 3).Format("2006-01-02")
	arrived := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			fmt.Fprintf(w, `[{"id":"f1","title":"Feed","start":"%s 10:00"}]`, future)
		case "/hang":
			arrived <- struct{}{}
			<-r.Context().Done()
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	writeJSONSource(t, inst, "a-ok", srv.URL+"/ok")
	writeJSONSource(t, inst, "z-hang", srv.URL+"/hang")
	before := map[string]string{}
	paths := []string{inst.EventsOutput(), filepath.Join(inst.SourcesDir(), "z-hang.json")}
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		before[p] = string(b)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-arrived
		cancel()
	}()

	// Act
	res, err := Fetch(ctx, httpfetch.New(), inst, settings.FetchSettings{AllowPrivateAddresses: true}, fixedNow, nil)

	// Assert
	if !errors.Is(err, sources.ErrShutdown) {
		t.Fatalf("err = %v, want one wrapping sources.ErrShutdown", err)
	}
	if res.Written {
		t.Error("Written = true, want false")
	}
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if string(b) != before[p] {
			t.Errorf("%s changed:\n%s", p, b)
		}
	}
	if b, _ := os.ReadFile(paths[1]); strings.Contains(string(b), "lastError") {
		t.Errorf("source file records an error:\n%s", b)
	}
}

func TestFetchTimeLimitStillRecordsLastError(t *testing.T) {
	// Arrange
	inst, _ := testInstance(t)
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()
	writeJSONSource(t, inst, "z-hang", srv.URL+"/hang")

	// Act
	_, err := Fetch(context.Background(), httpfetch.New(), inst, settings.FetchSettings{Timeout: 300 * time.Millisecond, AllowPrivateAddresses: true}, fixedNow, nil)

	// Assert
	if errors.Is(err, sources.ErrShutdown) {
		t.Fatalf("err = %v, a time limit is no shutdown", err)
	}
	b, _ := os.ReadFile(filepath.Join(inst.SourcesDir(), "z-hang.json"))
	if !strings.Contains(string(b), "lastError") {
		t.Errorf("source file lacks lastError:\n%s", b)
	}
}
