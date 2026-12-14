package sources

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// versionedSite serves body under every path except robots.txt, with the
// validators and Cache-Control the test sets, and answers conditional
// requests itself. It records the conditional headers it received.
type versionedSite struct {
	*httptest.Server
	mu           sync.Mutex
	body         string
	etag         string
	lastModified string
	cacheControl string
	robots       string
	requests     []http.Header
}

func newVersionedSite(t *testing.T, body, etag string) *versionedSite {
	t.Helper()
	s := &versionedSite{body: body, etag: etag}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if r.URL.Path == "/robots.txt" {
			if s.robots == "" {
				http.NotFound(w, r)
				return
			}
			_, _ = io.WriteString(w, s.robots)
			return
		}
		s.requests = append(s.requests, r.Header.Clone())
		if s.etag != "" {
			w.Header().Set("ETag", s.etag)
		}
		if s.lastModified != "" {
			w.Header().Set("Last-Modified", s.lastModified)
		}
		if s.cacheControl != "" {
			w.Header().Set("Cache-Control", s.cacheControl)
		}
		w.Header().Set("Content-Type", "application/json")
		if (s.etag != "" && r.Header.Get("If-None-Match") == s.etag) ||
			(s.etag == "" && s.lastModified != "" && r.Header.Get("If-Modified-Since") == s.lastModified) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		_, _ = io.WriteString(w, s.body)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *versionedSite) set(f func(s *versionedSite)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(s)
}

func (s *versionedSite) lastRequest() http.Header {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.requests) == 0 {
		return nil
	}
	return s.requests[len(s.requests)-1]
}

func (s *versionedSite) requestCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.requests)
}

// useCache switches the process-wide HTTP cache to a new one in dir for
// the rest of the test.
func useCache(t *testing.T, dir string) *HTTPCache {
	t.Helper()
	c, err := OpenHTTPCache(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	SetHTTPCache(c)
	t.Cleanup(func() { SetHTTPCache(nil) })
	return c
}

// newCachingClient is httpClient with its own robots.txt cache.
func newCachingClient() *http.Client {
	return &http.Client{Transport: withHTTPCache(newPoliteTransport(http.DefaultTransport))}
}

type fetched struct {
	status int
	body   string
	hits   int
	err    error
}

func cachedGet(t *testing.T, client *http.Client, url string) fetched {
	t.Helper()
	ctx, stats := WithFetchStats(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return fetched{err: err}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	return fetched{status: resp.StatusCode, body: string(body), hits: stats.CacheHits(), err: err}
}

func entryFiles(t *testing.T, dir string) []string {
	t.Helper()
	names, err := filepath.Glob(filepath.Join(dir, "*"+cacheExt))
	if err != nil {
		t.Fatal(err)
	}
	return names
}

func TestHTTPCacheServesNotModifiedAsStoredBody(t *testing.T) {
	// Arrange
	site := newVersionedSite(t, `[{"title":"v1"}]`, `"v1"`)
	useCache(t, t.TempDir())
	client := newCachingClient()
	first := cachedGet(t, client, site.URL+"/events")

	// Act
	second := cachedGet(t, client, site.URL+"/events")

	// Assert
	if first.err != nil || second.err != nil {
		t.Fatalf("errors: %v, %v", first.err, second.err)
	}
	if got := site.lastRequest().Get("If-None-Match"); got != `"v1"` {
		t.Errorf("If-None-Match = %q, want %q", got, `"v1"`)
	}
	if second.status != http.StatusOK || second.body != `[{"title":"v1"}]` || second.hits != 1 {
		t.Errorf("second response = %d %q with %d cache hit(s), want 200 with the stored body and 1 hit", second.status, second.body, second.hits)
	}
	if first.hits != 0 {
		t.Errorf("first response counted %d cache hit(s), want 0", first.hits)
	}
}

func TestHTTPCacheSendsIfModifiedSince(t *testing.T) {
	// Arrange
	lm := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC).Format(http.TimeFormat)
	site := newVersionedSite(t, "feed", "")
	site.set(func(s *versionedSite) { s.lastModified = lm })
	useCache(t, t.TempDir())
	client := newCachingClient()
	cachedGet(t, client, site.URL+"/feed")

	// Act
	got := cachedGet(t, client, site.URL+"/feed")

	// Assert
	if ims := site.lastRequest().Get("If-Modified-Since"); ims != lm {
		t.Errorf("If-Modified-Since = %q, want %q", ims, lm)
	}
	if got.body != "feed" || got.hits != 1 {
		t.Errorf("response = %q with %d hit(s), want the stored body and 1 hit", got.body, got.hits)
	}
}

func TestHTTPCacheReplacesEntryWhenContentChanged(t *testing.T) {
	// Arrange
	site := newVersionedSite(t, "old", `"1"`)
	useCache(t, t.TempDir())
	client := newCachingClient()
	cachedGet(t, client, site.URL+"/events")
	site.set(func(s *versionedSite) { s.body, s.etag = "new", `"2"` })

	// Act
	changed := cachedGet(t, client, site.URL+"/events")
	again := cachedGet(t, client, site.URL+"/events")

	// Assert
	if changed.body != "new" || changed.hits != 0 {
		t.Errorf("changed response = %q with %d hit(s), want the new body and no hit", changed.body, changed.hits)
	}
	if again.body != "new" || again.hits != 1 {
		t.Errorf("next response = %q with %d hit(s), want the new body from the cache", again.body, again.hits)
	}
}

func TestHTTPCacheStoresNothingWithoutPermission(t *testing.T) {
	tests := []struct {
		name         string
		etag         string
		cacheControl string
	}{
		{"no-store", `"v1"`, "max-age=0, no-store"},
		{"no validator", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			site := newVersionedSite(t, "body", tt.etag)
			site.set(func(s *versionedSite) { s.cacheControl = tt.cacheControl })
			dir := t.TempDir()
			useCache(t, dir)
			client := newCachingClient()
			cachedGet(t, client, site.URL+"/events")

			// Act
			got := cachedGet(t, client, site.URL+"/events")

			// Assert
			if inm := site.lastRequest().Get("If-None-Match"); inm != "" {
				t.Errorf("If-None-Match = %q, want none", inm)
			}
			if got.body != "body" || got.hits != 0 {
				t.Errorf("response = %q with %d hit(s), want the full body and no hit", got.body, got.hits)
			}
			if files := entryFiles(t, dir); len(files) != 0 {
				t.Errorf("cache entries = %v, want none", files)
			}
		})
	}
}

func TestHTTPCacheNoStoreRemovesAnOldEntry(t *testing.T) {
	// Arrange
	site := newVersionedSite(t, "v1", `"v1"`)
	dir := t.TempDir()
	useCache(t, dir)
	client := newCachingClient()
	cachedGet(t, client, site.URL+"/events")
	site.set(func(s *versionedSite) { s.etag, s.body, s.cacheControl = `"v2"`, "v2", "no-store" })

	// Act
	cachedGet(t, client, site.URL+"/events")

	// Assert
	if files := entryFiles(t, dir); len(files) != 0 {
		t.Errorf("cache entries = %v, want the old one removed", files)
	}
}

func TestHTTPCacheDiscardsDamagedEntries(t *testing.T) {
	tests := []struct {
		name   string
		damage func(entry []byte) []byte
	}{
		{"truncated body", func(e []byte) []byte { return e[:len(e)-3] }},
		{"altered body", func(e []byte) []byte {
			e[len(e)-1] ^= 0xff
			return e
		}},
		{"garbage", func([]byte) []byte { return []byte("\x00\x01not an entry") }},
		{"empty file", func([]byte) []byte { return nil }},
		{"broken metadata", func(e []byte) []byte {
			return append([]byte(cacheMagic+"{not json\n"), e[bytes.LastIndexByte(e, '\n')+1:]...)
		}},
		{"other URL", func(e []byte) []byte {
			return bytes.Replace(e, []byte("/events"), []byte("/elsewhere"), 1)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			site := newVersionedSite(t, `[{"title":"stored"}]`, `"v1"`)
			dir := t.TempDir()
			useCache(t, dir)
			client := newCachingClient()
			cachedGet(t, client, site.URL+"/events")
			files := entryFiles(t, dir)
			if len(files) != 1 {
				t.Fatalf("cache entries = %v, want 1", files)
			}
			raw, err := os.ReadFile(files[0])
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(files[0], tt.damage(raw), 0o600); err != nil {
				t.Fatal(err)
			}

			// Act
			got := cachedGet(t, client, site.URL+"/events")

			// Assert
			if inm := site.lastRequest().Get("If-None-Match"); inm != "" {
				t.Errorf("If-None-Match = %q, want a full request", inm)
			}
			if got.err != nil || got.body != `[{"title":"stored"}]` || got.hits != 0 {
				t.Errorf("response = %q, %v with %d hit(s), want the full body from the server", got.body, got.err, got.hits)
			}
			if again := cachedGet(t, client, site.URL+"/events"); again.hits != 1 {
				t.Errorf("after the refetch: %d hit(s), want the rewritten entry to be used", again.hits)
			}
		})
	}
}

func TestHTTPCacheNeverServesABlockedSource(t *testing.T) {
	// Arrange
	site := newVersionedSite(t, "events", `"v1"`)
	useCache(t, t.TempDir())
	cachedGet(t, newCachingClient(), site.URL+"/events")
	site.set(func(s *versionedSite) { s.robots = "User-agent: openLitfass\nDisallow: /\n" })
	before := site.requestCount()

	// Act
	got := cachedGet(t, newCachingClient(), site.URL+"/events")

	// Assert
	if BlockReason(got.err) != BlockRobots {
		t.Errorf("error = %v, want blocked by robots.txt", got.err)
	}
	if got.body != "" || got.hits != 0 || site.requestCount() != before {
		t.Errorf("response %q, %d hit(s), %d new request(s); want nothing served and no request", got.body, got.hits, site.requestCount()-before)
	}
}

func TestHTTPCacheSkipsUncacheableRequests(t *testing.T) {
	tests := []struct {
		name   string
		method string
		header string
		value  string
	}{
		{"HEAD", http.MethodHead, "", ""},
		{"credentials", http.MethodGet, "Authorization", "Bearer x"},
		{"request no-store", http.MethodGet, "Cache-Control", "no-store"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			site := newVersionedSite(t, "body", `"v1"`)
			dir := t.TempDir()
			useCache(t, dir)
			req := httptest.NewRequest(tt.method, site.URL+"/events", nil)
			req.RequestURI = ""
			if tt.header != "" {
				req.Header.Set(tt.header, tt.value)
			}

			// Act
			resp, err := newCachingClient().Do(req)

			// Assert
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if files := entryFiles(t, dir); len(files) != 0 {
				t.Errorf("cache entries = %v, want none", files)
			}
		})
	}
}

func TestHTTPCachePruneRemovesEntriesNotUsedInTheRun(t *testing.T) {
	// Arrange
	site := newVersionedSite(t, "body", `"v1"`)
	dir := t.TempDir()
	useCache(t, dir)
	client := newCachingClient()
	cachedGet(t, client, site.URL+"/kept")
	cachedGet(t, client, site.URL+"/gone")
	if err := os.WriteFile(filepath.Join(dir, cacheTmp+"left-over"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	next := useCache(t, dir)
	cachedGet(t, client, site.URL+"/kept")

	// Act
	res, err := next.Prune(true)

	// Assert
	if err != nil || res.Removed != 2 {
		t.Errorf("Prune(true) removed %d, %v; want 2 (the unused entry and the temporary file)", res.Removed, err)
	}
	files := entryFiles(t, dir)
	if len(files) != 1 || !strings.HasPrefix(filepath.Base(files[0]), keyFor(site.URL+"/kept")) {
		t.Errorf("cache entries = %v, want only the one for /kept", files)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, cacheTmp+"*")); len(left) != 0 {
		t.Errorf("temporary files = %v, want none", left)
	}
}

func keyFor(url string) string {
	sum := sha256.Sum256([]byte(url + "\n"))
	return hex.EncodeToString(sum[:])
}

func TestHTTPCacheOffWithoutCache(t *testing.T) {
	// Arrange
	site := newVersionedSite(t, "body", `"v1"`)
	SetHTTPCache(nil)
	client := newCachingClient()
	cachedGet(t, client, site.URL+"/events")

	// Act
	got := cachedGet(t, client, site.URL+"/events")

	// Assert
	if inm := site.lastRequest().Get("If-None-Match"); inm != "" || got.hits != 0 {
		t.Errorf("If-None-Match = %q, hits = %d; want a plain request", inm, got.hits)
	}
}

// etagged answers like h, plus an ETag of the body and 304 for a matching
// If-None-Match (http.ServeContent), like a typical web server.
func etagged(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		body := rec.Body.Bytes()
		sum := sha256.Sum256(body)
		w.Header().Set("ETag", `"`+hex.EncodeToString(sum[:8])+`"`)
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
	})
}

func TestHTTPCacheServesAMultiStepSourceUnchanged(t *testing.T) {
	// Arrange
	ws := newWidgetServer(t)
	site := httptest.NewServer(etagged(ws.Config.Handler))
	t.Cleanup(site.Close)
	cfg := stepConfig(t, `{
  "type": "html",
  "daysAhead": 10,
  "steps": [{
    "url": "`+site.URL+`/list?from={today}&to={until}",
    "collect": { "ids": { "selector": "[data-idents]", "attr": "data-idents", "split": "," } }
  }],
  "url": "`+site.URL+`/items?layout=list",
  "forEach": { "var": "ids", "param": "object[]", "batch": 2 },`+widgetItemFields+`
}`)
	useCache(t, t.TempDir())
	first := titles(t, cfg)
	ctx, stats := WithFetchStats(context.Background())

	// Act
	evs, err := newStepSource(cfg, newTypedSource).Fetch(ctx)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	second := make([]string, 0, len(evs))
	for i := range evs {
		second = append(second, evs[i].Title)
	}
	if strings.Join(second, ",") != strings.Join(first, ",") || len(first) != 3 {
		t.Errorf("titles from the cache = %v, first run = %v; want the same 3", second, first)
	}
	if stats.CacheHits() != 3 {
		t.Errorf("cache hits = %d, want 3 (list and two item batches)", stats.CacheHits())
	}
}

// fakeEntry is an entry file for Prune, which looks only at names, sizes
// and modification times.
type fakeEntry struct {
	key  string
	size int
	age  time.Duration
	used bool
}

func writeFakeEntries(t *testing.T, c *HTTPCache, entries []fakeEntry) {
	t.Helper()
	for _, e := range entries {
		path := c.path(e.key)
		if err := os.WriteFile(path, make([]byte, e.size), 0o600); err != nil {
			t.Fatal(err)
		}
		mod := time.Now().Add(-e.age)
		if err := os.Chtimes(path, mod, mod); err != nil {
			t.Fatal(err)
		}
		if e.used {
			c.markUsed(e.key)
		}
	}
}

func entryKeys(t *testing.T, dir string) []string {
	t.Helper()
	var keys []string
	for _, f := range entryFiles(t, dir) {
		keys = append(keys, strings.TrimSuffix(filepath.Base(f), cacheExt))
	}
	slices.Sort(keys)
	return keys
}

func TestHTTPCachePrune(t *testing.T) {
	const day = 24 * time.Hour
	tests := []struct {
		name     string
		maxBytes int64
		complete bool
		entries  []fakeEntry
		want     []string
		wantRes  PruneResult
	}{
		{
			name:    "complete run removes every unused entry", maxBytes: 1 << 20, complete: true,
			entries: []fakeEntry{{key: "new-unused", size: 10}, {key: "old-used", size: 10, age: 30 * day, used: true}},
			want:    []string{"old-used"},
			wantRes: PruneResult{Removed: 1, Entries: 1, Bytes: 10},
		},
		{
			name:    "incomplete run keeps recent unused entries", maxBytes: 1 << 20,
			entries: []fakeEntry{{key: "recent-unused", size: 10, age: 6 * day}, {key: "used", size: 10, used: true}},
			want:    []string{"recent-unused", "used"},
			wantRes: PruneResult{Entries: 2, Bytes: 20},
		},
		{
			name:    "incomplete run removes unused entries older than the age limit", maxBytes: 1 << 20,
			entries: []fakeEntry{{key: "old-unused", size: 10, age: 8 * day}, {key: "old-used", size: 10, age: 8 * day, used: true}},
			want:    []string{"old-used"},
			wantRes: PruneResult{Removed: 1, Entries: 1, Bytes: 10},
		},
		{
			name: "size limit removes unused entries first, oldest first", maxBytes: 2000,
			entries: []fakeEntry{
				{key: "a-used-oldest", size: 1000, age: 3 * day, used: true},
				{key: "b-unused-old", size: 1000, age: 2 * day},
				{key: "c-unused-new", size: 1000, age: day},
				{key: "d-used-new", size: 1000, used: true},
			},
			want:    []string{"a-used-oldest", "d-used-new"},
			wantRes: PruneResult{Removed: 2, OverSize: 2, Entries: 2, Bytes: 2000},
		},
		{
			name:    "size limit removes entries of this run when they alone exceed it", maxBytes: 1500,
			entries: []fakeEntry{{key: "a-used-old", size: 1000, age: time.Hour, used: true}, {key: "b-used-new", size: 1000, used: true}},
			want:    []string{"b-used-new"},
			wantRes: PruneResult{Removed: 1, OverSize: 1, UsedOverSize: 1, Entries: 1, Bytes: 1000},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			dir := t.TempDir()
			c, err := OpenHTTPCache(dir, tt.maxBytes)
			if err != nil {
				t.Fatal(err)
			}
			writeFakeEntries(t, c, tt.entries)

			// Act
			res, err := c.Prune(tt.complete)

			// Assert
			if err != nil {
				t.Fatal(err)
			}
			if res != tt.wantRes {
				t.Errorf("Prune(%t) = %+v, want %+v", tt.complete, res, tt.wantRes)
			}
			if got := entryKeys(t, dir); !slices.Equal(got, tt.want) {
				t.Errorf("entries left = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestHTTPCachePruneRemovesTemporaryFilesAfterAnIncompleteRun(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	c, err := OpenHTTPCache(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, cacheTmp+"left-over"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Act
	res, err := c.Prune(false)

	// Assert
	if err != nil || res.Removed != 1 {
		t.Errorf("Prune(false) removed %d, %v; want the temporary file", res.Removed, err)
	}
}

// The scenario of issue #125: every run ends at the run time limit, and
// the source's URLs change with every run (a date or a cursor in them).
// Without a size limit the cache grew by the run's responses every time.
func TestHTTPCacheStaysWithinItsLimitWhenRunsNeverComplete(t *testing.T) {
	// Arrange
	const limit = 64 << 10
	page := strings.Repeat("x", 10<<10)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("ETag", `"`+r.URL.RawQuery+`"`)
		_, _ = io.WriteString(w, page)
	}))
	t.Cleanup(site.Close)
	dir := t.TempDir()
	client := newCachingClient()

	for run := range 10 {
		c, err := OpenHTTPCache(dir, limit)
		if err != nil {
			t.Fatal(err)
		}
		SetHTTPCache(c)
		t.Cleanup(func() { SetHTTPCache(nil) })
		for p := range 3 {
			if got := cachedGet(t, client, fmt.Sprintf("%s/events?run=%d&page=%d", site.URL, run, p)); got.err != nil || got.body != page {
				t.Fatalf("run %d page %d: %d bytes, %v", run, p, len(got.body), got.err)
			}
		}

		// Act
		res, err := c.Prune(false)

		// Assert
		if err != nil {
			t.Fatal(err)
		}
		if size := dirSize(t, dir); size > limit || res.Bytes != size {
			t.Fatalf("after run %d the cache holds %d bytes (Prune says %d), want at most %d", run, size, res.Bytes, limit)
		}
		if res.UsedOverSize != 0 {
			t.Fatalf("run %d: Prune removed %d entries of the run itself, want only older ones", run, res.UsedOverSize)
		}
	}
}

func dirSize(t *testing.T, dir string) int64 {
	t.Helper()
	var size int64
	for _, f := range entryFiles(t, dir) {
		info, err := os.Stat(f)
		if err != nil {
			t.Fatal(err)
		}
		size += info.Size()
	}
	return size
}

func TestHTTPCacheDoesNotStoreLargeBodies(t *testing.T) {
	// Arrange
	body := strings.Repeat("x", cacheMaxBody+1)
	site := newVersionedSite(t, body, `"v1"`)
	dir := t.TempDir()
	useCache(t, dir)
	client := newCachingClient()

	// Act
	got := cachedGet(t, client, site.URL+"/large")

	// Assert
	if got.err != nil || got.body != body {
		t.Errorf("got %d bytes, %v; want the whole body of %d bytes", len(got.body), got.err, len(body))
	}
	if files := entryFiles(t, dir); len(files) != 0 {
		t.Errorf("cache entries = %v, want none for a body above %d bytes", files, cacheMaxBody)
	}
}

func TestHTTPCacheMarksAnUnchangedEntryAsUsed(t *testing.T) {
	// Arrange
	site := newVersionedSite(t, "body", `"v1"`)
	dir := t.TempDir()
	useCache(t, dir)
	client := newCachingClient()
	cachedGet(t, client, site.URL+"/events")
	files := entryFiles(t, dir)
	if len(files) != 1 {
		t.Fatalf("cache entries = %v, want one", files)
	}
	old := time.Now().Add(-30 * 24 * time.Hour)
	if err := os.Chtimes(files[0], old, old); err != nil {
		t.Fatal(err)
	}

	// Act
	got := cachedGet(t, client, site.URL+"/events")

	// Assert
	info, err := os.Stat(files[0])
	if err != nil {
		t.Fatal(err)
	}
	if got.hits != 1 || time.Since(info.ModTime()) > time.Hour {
		t.Errorf("hits = %d, entry modified %s; want a cache hit that touches the entry", got.hits, info.ModTime())
	}
}
