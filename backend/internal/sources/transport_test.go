package sources

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/httpfetch"
	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/mapping"
)

// guardedClient is a client that refuses private addresses. With no
// servers it is the production default. Given loopback test servers, which
// stand in for public hosts, it reaches those and refuses every other
// address as httpfetch's dial guard (tested in package httpfetch) refuses
// a private one.
func guardedClient(public ...*httptest.Server) *httpfetch.Client {
	if len(public) == 0 {
		return httpfetch.New()
	}
	allowed := map[string]bool{}
	for _, srv := range public {
		allowed[srv.Listener.Addr().String()] = true
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	dialer := &net.Dialer{Control: func(_, address string, _ syscall.RawConn) error {
		if allowed[address] {
			return nil
		}
		host, _, _ := net.SplitHostPort(address)
		return &httpfetch.PrivateAddressError{Address: host}
	}}
	tr.DialContext = dialer.DialContext
	return httpfetch.New(httpfetch.WithTransport(tr))
}

// privateAddressError returns the *httpfetch.PrivateAddressError in err's
// chain, or nil.
func privateAddressError(err error) *httpfetch.PrivateAddressError {
	var p *httpfetch.PrivateAddressError
	if errors.As(err, &p) {
		return p
	}
	return nil
}

// internalService is a service only reachable from the instance; it counts
// every request, robots.txt and tdmrep.json included.
func internalService(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path == "/robots.txt" || r.URL.Path == "/.well-known/tdmrep.json" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{"events":[{"id":"s","title":"Secret","start":"%s 10:00:00"}]}`, day(1))
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

// publisher is a public site whose handler answers the paths other than
// robots.txt and tdmrep.json.
func publisher(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" || r.URL.Path == "/.well-known/tdmrep.json" {
			http.NotFound(w, r)
			return
		}
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// captureLog returns a logger that writes into the returned buffer, in the
// text format.
func captureLog() (*slog.Logger, *bytes.Buffer) {
	var buf bytes.Buffer
	return logging.New(&buf, logging.FormatText, logging.LevelDebug), &buf
}

// uaRecorder is a site whose robots.txt allows everything and which notes
// the User-Agent of every request by path.
type uaRecorder struct {
	*httptest.Server
	mu  sync.Mutex
	got map[string]string
}

func newUARecorder(t *testing.T, robots string) *uaRecorder {
	t.Helper()
	rec := &uaRecorder{got: map[string]string{}}
	rec.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.mu.Lock()
		rec.got[r.URL.Path] = r.Header.Get("User-Agent")
		rec.mu.Unlock()
		if r.URL.Path == "/robots.txt" {
			if robots == "" {
				http.NotFound(w, r)
				return
			}
			w.Write([]byte(robots))
			return
		}
		w.Write([]byte("[]"))
	}))
	t.Cleanup(rec.Close)
	return rec
}

func (r *uaRecorder) userAgent(path string) (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ua, ok := r.got[path]
	return ua, ok
}

func (r *uaRecorder) hit(path string) bool {
	_, ok := r.userAgent(path)
	return ok
}

// otherHost is srv's URL under another host name: the test servers listen
// on 127.0.0.1, so "localhost" is a second host on the same port.
func otherHost(srv *httptest.Server) string {
	return strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
}

// useCache opens an HTTP cache in dir.
func useCache(t *testing.T, dir string) *httpfetch.HTTPCache {
	t.Helper()
	c, err := httpfetch.OpenHTTPCache(dir, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func entryFiles(t *testing.T, dir string) []string {
	t.Helper()
	names, err := filepath.Glob(filepath.Join(dir, "*.entry"))
	if err != nil {
		t.Fatal(err)
	}
	return names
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

// optOutSite serves one page with the given opt-out signals; robots.txt
// allows everything.
type optOutSite struct {
	tdmrep      string // body of /.well-known/tdmrep.json; "" answers 404
	header      http.Header
	contentType string
	status      int
	body        string
}

//nolint:gocognit // existing code over the size and complexity limits, reduced on its next change (#238)
func (s optOutSite) start(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			http.NotFound(w, r)
		case "/.well-known/tdmrep.json":
			if s.tdmrep == "" {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(s.tdmrep))
		default:
			for k, vs := range s.header {
				for _, v := range vs {
					w.Header().Add(k, v)
				}
			}
			ct := s.contentType
			if ct == "" {
				ct = "application/json"
			}
			w.Header().Set("Content-Type", ct)
			if s.status != 0 {
				w.WriteHeader(s.status)
			}
			body := s.body
			if body == "" {
				body = "[]"
			}
			w.Write([]byte(body))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func hdr(kv ...string) http.Header {
	h := http.Header{}
	for i := 0; i < len(kv); i += 2 {
		h.Add(kv[i], kv[i+1])
	}
	return h
}

func htmlPage(head string) string {
	return "<!doctype html><html><head><title>Events</title>" + head + "</head><body><p>Konzert</p></body></html>"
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

// zeros is an endless body that counts how much of it was read.
type zeros struct{ read int64 }

func (z *zeros) Read(p []byte) (int, error) {
	clear(p)
	z.read += int64(len(p))
	return len(p), nil
}

// newGzipBombServer answers /feed with a gzip stream that unpacks to size
// zero bytes; it is written piece by piece, so the server never holds it.
func newGzipBombServer(t *testing.T, size int64, header http.Header) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/feed", func(w http.ResponseWriter, _ *http.Request) {
		for k, v := range header {
			w.Header()[k] = v
		}
		w.Header().Set("Content-Encoding", "gzip")
		zw := gzip.NewWriter(w)
		_, _ = io.Copy(zw, io.LimitReader(&zeros{}, size))
		_ = zw.Close()
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestEverySourceTypeSendsTheUserAgent(t *testing.T) {
	t.Parallel()
	run := runAt(liveClock, httpfetch.WithUserAgent("1.2.3", "https://instance.example"))
	want := "openLitfass/1.2.3 (+https://openlitfass.org; +https://instance.example)"
	rec := newUARecorder(t, "")
	m := &mapping.SourceMapping{Title: mapping.FieldRule{Path: "title"}}

	tests := []struct {
		name  string
		path  string
		fetch func(ctx context.Context) error
	}{
		{"rss", "/rss", func(ctx context.Context) error {
			_, err := NewRSSSource(config.SourceConfig{Name: "rss", URL: rec.URL + "/rss", Mapping: m}, run).Fetch(ctx)
			return err
		}},
		{"json", "/json", func(ctx context.Context) error {
			_, err := NewJSONSource(config.SourceConfig{Name: "json", URL: rec.URL + "/json", Mapping: m}, run).Fetch(ctx)
			return err
		}},
		{"html", "/html", func(ctx context.Context) error {
			_, err := NewHTMLSource(config.SourceConfig{Name: "html", URL: rec.URL + "/html", ItemSelector: "div", Mapping: m}, run).Fetch(ctx)
			return err
		}},
		{"ical", "/ical", func(ctx context.Context) error {
			_, err := NewICalSource(config.SourceConfig{Name: "ical", URL: rec.URL + "/ical"}, run).Fetch(ctx)
			return err
		}},
		{"wcs", "/wp-admin/admin-ajax.php", func(ctx context.Context) error {
			_, err := NewWCSSource(config.SourceConfig{Name: "wcs", URL: rec.URL}, run).Fetch(ctx)
			return err
		}},
		{"step", "/step", func(ctx context.Context) error {
			_, err := fetchBody(ctx, run.Client, rec.URL+"/step", "text/html")
			return err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act: parse errors on the dummy body don't matter here.
			_ = tt.fetch(context.Background())

			// Assert
			got, ok := rec.userAgent(tt.path)
			if !ok {
				t.Fatalf("%s was not requested", tt.path)
			}
			if got != want {
				t.Errorf("User-Agent = %q, want %q", got, want)
			}
		})
	}
	if got, _ := rec.userAgent("/robots.txt"); got != want {
		t.Errorf("robots.txt User-Agent = %q, want %q", got, want)
	}
}

func TestBlockedSourceReportsTheReason(t *testing.T) {
	t.Parallel()
	// Arrange
	rec := newUARecorder(t, "User-agent: openLitfass\nDisallow: /\n")
	src := NewJSONSource(config.SourceConfig{Name: "closed", URL: rec.URL + "/events", Mapping: &mapping.SourceMapping{}}, runAt(liveClock))

	// Act
	_, err := src.Fetch(context.Background())

	// Assert
	if httpfetch.BlockReason(err) != httpfetch.BlockRobots {
		t.Fatalf("err = %v, want reason %q", err, httpfetch.BlockRobots)
	}
	if rec.hit("/events") {
		t.Error("blocked request reached the server")
	}
}

func TestFetchBodyRejectsAGzipBomb(t *testing.T) {
	t.Parallel()
	// Arrange
	srv := newGzipBombServer(t, 8*httpfetch.MaxResponseBody, nil)

	// Act
	body, err := fetchBody(context.Background(), testClient(), srv.URL+"/feed", "*/*")

	// Assert
	if !errors.Is(err, httpfetch.ErrResponseTooLarge) || body != nil {
		t.Errorf("fetchBody = %d bytes, %v; want no bytes and %v", len(body), err, httpfetch.ErrResponseTooLarge)
	}
	if reason := httpfetch.BlockReason(err); reason != "" {
		t.Errorf("BlockReason = %q, want an ordinary source error, not an opt-out", reason)
	}
}

func TestFetchBodyRejectsAnOversizedCacheableResponse(t *testing.T) {
	t.Parallel()
	// Arrange
	srv := newGzipBombServer(t, 2*httpfetch.MaxResponseBody, http.Header{"Etag": {`"v1"`}})
	dir := t.TempDir()

	// Act
	_, err := fetchBody(context.Background(), testClient(httpfetch.WithHTTPCache(useCache(t, dir))), srv.URL+"/feed", "*/*")

	// Assert
	if !errors.Is(err, httpfetch.ErrResponseTooLarge) {
		t.Errorf("err = %v, want %v", err, httpfetch.ErrResponseTooLarge)
	}
	if files := entryFiles(t, dir); len(files) != 0 {
		t.Errorf("cache entries = %v, want none", files)
	}
}

func TestSourcesRejectAnOversizedResponse(t *testing.T) {
	t.Parallel()
	srv := newGzipBombServer(t, 2*httpfetch.MaxResponseBody, nil)
	for _, typ := range []string{"rss", "json", "ical", "html"} {
		t.Run(typ, func(t *testing.T) {
			// Arrange
			cfg := stepConfig(t, `{"type": "`+typ+`", "url": "`+srv.URL+`/feed", "itemSelector": ".event"}`)

			// Act
			_, err := newTypedSource(cfg, runAt(liveClock)).Fetch(context.Background())

			// Assert
			if !errors.Is(err, httpfetch.ErrResponseTooLarge) {
				t.Errorf("err = %v, want %v", err, httpfetch.ErrResponseTooLarge)
			}
		})
	}
}

func TestHTTPCacheServesAMultiStepSourceUnchanged(t *testing.T) {
	t.Parallel()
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
	run := runAt(liveClock, httpfetch.WithHTTPCache(useCache(t, t.TempDir())))
	first := titlesWith(t, cfg, run)
	ctx, stats := httpfetch.WithFetchStats(context.Background())

	// Act
	evs, err := newStepSource(cfg, newTypedSource, run).Fetch(ctx)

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

func TestStepSourceStopsAtARateLimit(t *testing.T) {
	t.Parallel()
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
	src := newStepSource(cfg, newTypedSource, runAt(liveClock))

	// Act
	_, err := src.Fetch(context.Background())

	// Assert
	if httpfetch.BlockReason(err) != httpfetch.BlockRateLimit {
		t.Fatalf("err = %v, want BlockedError %q", err, httpfetch.BlockRateLimit)
	}
	if n := srv.hitsOf("/events"); n != 1 {
		t.Errorf("/events requested %d times, want 1", n)
	}
}
