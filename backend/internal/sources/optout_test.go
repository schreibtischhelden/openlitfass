package sources

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/mapping"
)

// optOutSite serves one page with the given opt-out signals; robots.txt
// allows everything.
type optOutSite struct {
	tdmrep      string // body of /.well-known/tdmrep.json; "" answers 404
	header      http.Header
	contentType string
	status      int
	body        string
}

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

func politeGetBody(ctx context.Context, tr *politeTransport, url string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	resp, err := (&http.Client{Transport: tr}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return string(b), err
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

func TestTDMReservation(t *testing.T) {
	tests := []struct {
		name    string
		site    optOutSite
		path    string
		blocked bool
	}{
		{"no signals", optOutSite{}, "/events", false},
		{"file reserves the whole site", optOutSite{tdmrep: `[{"location":"/","tdm-reservation":1}]`}, "/events", true},
		{"file reserves another directory", optOutSite{tdmrep: `[{"location":"/press/","tdm-reservation":1}]`}, "/events", false},
		{"file says not reserved", optOutSite{tdmrep: `[{"location":"/","tdm-reservation":0}]`}, "/events", false},
		{"first matching rule wins", optOutSite{tdmrep: `[{"location":"/events","tdm-reservation":0},{"location":"/","tdm-reservation":1}]`}, "/events/1", false},
		{"wildcard location", optOutSite{tdmrep: `[{"location":"/*.ics","tdm-reservation":1}]`}, "/cal/all.ics", true},
		{"end anchor", optOutSite{tdmrep: `[{"location":"/events$","tdm-reservation":1}]`}, "/events/1", false},
		{"boolean value", optOutSite{tdmrep: `[{"location":"/","tdm-reservation":true}]`}, "/events", true},
		{"invalid value is unset", optOutSite{tdmrep: `[{"location":"/","tdm-reservation":"yes"}]`}, "/events", false},
		{"invalid file is no statement", optOutSite{tdmrep: `{not json`}, "/events", false},
		{"header reserves", optOutSite{header: hdr("tdm-reservation", "1")}, "/events", true},
		{"header overrides the file", optOutSite{tdmrep: `[{"location":"/","tdm-reservation":1}]`, header: hdr("tdm-reservation", "0")}, "/events", false},
		{"meta reserves", optOutSite{contentType: "text/html; charset=utf-8", body: htmlPage(`<meta name="tdm-reservation" content="1">`)}, "/events", true},
		{"meta overrides the header", optOutSite{header: hdr("tdm-reservation", "1"), contentType: "text/html", body: htmlPage(`<meta name="tdm-reservation" content="0">`)}, "/events", false},
		{"meta ignored outside HTML", optOutSite{contentType: "application/rss+xml", body: htmlPage(`<meta name="tdm-reservation" content="1">`)}, "/events", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			srv := tt.site.start(t)

			// Act
			_, err := politeGetBody(context.Background(), newPoliteTransport(http.DefaultTransport), srv.URL+tt.path)

			// Assert
			gotBlocked := BlockReason(err) == BlockTDM
			if gotBlocked != tt.blocked {
				t.Fatalf("blocked = %v (err %v), want %v", gotBlocked, err, tt.blocked)
			}
			if !tt.blocked && err != nil {
				t.Errorf("unexpected error: %v", err)
			}
		})
	}
}

func TestNoindex(t *testing.T) {
	tests := []struct {
		name    string
		site    optOutSite
		blocked bool
	}{
		{"no signals", optOutSite{}, false},
		{"X-Robots-Tag noindex", optOutSite{header: hdr("X-Robots-Tag", "noindex")}, true},
		{"X-Robots-Tag none", optOutSite{header: hdr("X-Robots-Tag", "none")}, true},
		{"X-Robots-Tag noarchive in a list", optOutSite{header: hdr("X-Robots-Tag", "nofollow, NOARCHIVE")}, true},
		{"X-Robots-Tag nofollow only", optOutSite{header: hdr("X-Robots-Tag", "nofollow, nosnippet")}, false},
		{"X-Robots-Tag for another crawler", optOutSite{header: hdr("X-Robots-Tag", "googlebot: noindex")}, false},
		{"X-Robots-Tag for openLitfass", optOutSite{header: hdr("X-Robots-Tag", "OpenLitfass: noindex")}, true},
		{"X-Robots-Tag second header for openLitfass", optOutSite{header: hdr("X-Robots-Tag", "googlebot: noindex", "X-Robots-Tag", "openlitfass: noarchive")}, true},
		{"X-Robots-Tag crawler switch in one header", optOutSite{header: hdr("X-Robots-Tag", "googlebot: noindex, openlitfass: nofollow")}, false},
		{"X-Robots-Tag parameter directive is no crawler", optOutSite{header: hdr("X-Robots-Tag", "max-snippet: 20, noindex")}, true},
		{"meta robots noindex", optOutSite{contentType: "text/html", body: htmlPage(`<meta name="robots" content="index, noindex">`)}, true},
		{"meta for openLitfass", optOutSite{contentType: "text/html", body: htmlPage(`<META NAME="openLitfass" CONTENT="noarchive"/>`)}, true},
		{"meta for another crawler", optOutSite{contentType: "text/html", body: htmlPage(`<meta name="googlebot" content="noindex">`)}, false},
		{"meta after head is not read", optOutSite{contentType: "text/html", body: htmlPage("") + `<meta name="robots" content="noindex">`}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange: a page a source scrapes.
			srv := tt.site.start(t)

			// Act
			_, err := politeGetBody(asHTMLPage(context.Background()), newPoliteTransport(http.DefaultTransport), srv.URL+"/events")

			// Assert
			gotBlocked := BlockReason(err) == BlockNoindex
			if gotBlocked != tt.blocked {
				t.Fatalf("blocked = %v (err %v), want %v", gotBlocked, err, tt.blocked)
			}
			if !tt.blocked && err != nil {
				t.Errorf("unexpected error: %v", err)
			}
		})
	}
}

func TestNoindexOutsideScrapedPages(t *testing.T) {
	tests := []struct {
		name    string
		site    optOutSite
		blocked bool
	}{
		{"generic header on a feed", optOutSite{header: hdr("X-Robots-Tag", "noindex, follow"), contentType: "application/rss+xml"}, false},
		{"generic header on JSON labelled HTML", optOutSite{header: hdr("X-Robots-Tag", "noindex"), contentType: "text/html"}, false},
		{"generic meta", optOutSite{contentType: "text/html", body: htmlPage(`<meta name="robots" content="noindex">`)}, false},
		{"header for openLitfass", optOutSite{header: hdr("X-Robots-Tag", "openlitfass: noindex"), contentType: "text/calendar"}, true},
		{"meta for openLitfass", optOutSite{contentType: "text/html", body: htmlPage(`<meta name="openlitfass" content="none">`)}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange: a feed or API request, not a scraped page.
			srv := tt.site.start(t)

			// Act
			_, err := politeGetBody(context.Background(), newPoliteTransport(http.DefaultTransport), srv.URL+"/events")

			// Assert
			gotBlocked := BlockReason(err) == BlockNoindex
			if gotBlocked != tt.blocked {
				t.Fatalf("blocked = %v (err %v), want %v", gotBlocked, err, tt.blocked)
			}
		})
	}
}

func TestHTMLSourceAndStepAreScrapedPages(t *testing.T) {
	// Arrange
	srv := optOutSite{header: hdr("X-Robots-Tag", "noindex"), contentType: "text/html", body: htmlPage("")}.start(t)
	src := NewHTMLSource(config.SourceConfig{Name: "page", URL: srv.URL + "/events", ItemSelector: "p"})
	step := config.Step{URL: srv.URL + "/list", Collect: map[string]config.CollectRule{"ids": {Selector: "p"}}}

	// Act
	_, srcErr := src.Fetch(context.Background())
	stepErr := runStep(context.Background(), step, map[string][]string{})

	// Assert
	if BlockReason(srcErr) != BlockNoindex || BlockReason(stepErr) != BlockNoindex {
		t.Errorf("source err = %v, step err = %v; want both blocked by noindex", srcErr, stepErr)
	}
}

func TestAuthStatusBlocksWithoutOverride(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			// Arrange: every override is set; none applies to auth.
			srv := optOutSite{status: status}.start(t)
			src := withIgnoreRobots(withIgnoreTdm(withIgnoreNoindex(
				NewJSONSource(config.SourceConfig{Name: "members", URL: srv.URL + "/events", Mapping: &mapping.SourceMapping{}}))))

			// Act
			_, err := src.Fetch(context.Background())

			// Assert
			var blocked *BlockedError
			if !errors.As(err, &blocked) || blocked.Reason != BlockAuth {
				t.Fatalf("err = %v, want an auth BlockedError", err)
			}
			if !strings.Contains(blocked.Detail, http.StatusText(status)) {
				t.Errorf("detail %q doesn't name the status", blocked.Detail)
			}
		})
	}
}

func TestIgnoreTdmSkipsTheCheck(t *testing.T) {
	// Arrange
	var fileRequested bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/tdmrep.json":
			fileRequested = true
			w.Write([]byte(`[{"location":"/","tdm-reservation":1}]`))
		case "/events":
			w.Header().Set("tdm-reservation", "1")
			w.Write([]byte("[]"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	src := withIgnoreTdm(NewJSONSource(config.SourceConfig{Name: "allowed", URL: srv.URL + "/events", Mapping: &mapping.SourceMapping{}}))

	// Act
	_, err := src.Fetch(context.Background())

	// Assert
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if fileRequested {
		t.Error("tdmrep.json requested despite ignoreTdm")
	}
}

func TestIgnoreNoindexSkipsTheCheck(t *testing.T) {
	// Arrange
	srv := optOutSite{header: hdr("X-Robots-Tag", "noindex", "X-Robots-Tag", "openlitfass: noarchive"), contentType: "text/html",
		body: htmlPage(`<meta name="robots" content="noarchive"><meta name="openlitfass" content="noindex">`)}.start(t)
	src := withIgnoreNoindex(NewHTMLSource(config.SourceConfig{Name: "allowed", URL: srv.URL + "/events", ItemSelector: "p"}))

	// Act
	_, err := src.Fetch(context.Background())

	// Assert
	if err != nil {
		t.Fatalf("err = %v, want none", err)
	}
}

func TestIgnoreTdmDoesNotSkipNoindex(t *testing.T) {
	// Arrange
	srv := optOutSite{header: hdr("tdm-reservation", "1", "X-Robots-Tag", "openlitfass: noindex")}.start(t)
	src := withIgnoreTdm(NewJSONSource(config.SourceConfig{Name: "half", URL: srv.URL + "/events", Mapping: &mapping.SourceMapping{}}))

	// Act
	_, err := src.Fetch(context.Background())

	// Assert
	if BlockReason(err) != BlockNoindex {
		t.Fatalf("err = %v, want reason %q", err, BlockNoindex)
	}
}

func TestHeadScanKeepsTheWholePage(t *testing.T) {
	// Arrange: a page larger than any read buffer, with a harmless meta.
	page := htmlPage(`<meta name="robots" content="index, follow">`) + strings.Repeat("<p>Lesung im Park</p>\n", 20000)
	srv := optOutSite{contentType: "text/html", body: page}.start(t)

	// Act
	got, err := politeGetBody(context.Background(), newPoliteTransport(http.DefaultTransport), srv.URL+"/events")

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if got != page {
		t.Errorf("body has %d bytes, want the original %d", len(got), len(page))
	}
}

func TestTDMRepIsCachedPerOrigin(t *testing.T) {
	// Arrange
	var hits int
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/.well-known/tdmrep.json" {
			mu.Lock()
			hits++
			mu.Unlock()
			w.Write([]byte(`[]`))
		}
	}))
	defer srv.Close()
	tr := newPoliteTransport(http.DefaultTransport)
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	tr.tdmrep.now = func() time.Time { return now }

	// Act
	for _, p := range []string{"/a", "/b", "/c"} {
		if _, err := politeGetBody(context.Background(), tr, srv.URL+p); err != nil {
			t.Fatal(err)
		}
	}
	first := hits
	now = now.Add(robotsTTL + time.Minute)
	if _, err := politeGetBody(context.Background(), tr, srv.URL+"/d"); err != nil {
		t.Fatal(err)
	}

	// Assert
	if first != 1 || hits != 2 {
		t.Errorf("tdmrep.json fetched %d times for 3 requests, %d after expiry; want 1, 2", first, hits)
	}
}

func TestOptOutOnNotModifiedBlocksTheCachedPage(t *testing.T) {
	// Arrange: the page is cached; then the publisher adds an opt-out
	// header while the content stays the same (304).
	var mu sync.Mutex
	reserved := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/events" {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("ETag", `"v1"`)
		if reserved {
			w.Header().Set("tdm-reservation", "1")
		}
		if r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Write([]byte("[]"))
	}))
	defer srv.Close()
	dir := t.TempDir()
	useCache(t, dir)
	if got := cachedGet(t, newCachingClient(), srv.URL+"/events"); got.err != nil {
		t.Fatal(got.err)
	}
	mu.Lock()
	reserved = true
	mu.Unlock()

	// Act
	got := cachedGet(t, newCachingClient(), srv.URL+"/events")

	// Assert
	if BlockReason(got.err) != BlockTDM {
		t.Fatalf("err = %v, want a tdm block", got.err)
	}
	if files := entryFiles(t, dir); len(files) != 0 {
		t.Errorf("cache still holds %d entr(ies) of the blocked page", len(files))
	}
}

func TestBlockedResponseIsNotCached(t *testing.T) {
	// Arrange
	srv := optOutSite{header: hdr("ETag", `"v1"`, "X-Robots-Tag", "openlitfass: noindex")}.start(t)
	dir := t.TempDir()
	useCache(t, dir)

	// Act
	got := cachedGet(t, newCachingClient(), srv.URL+"/events")

	// Assert
	if BlockReason(got.err) != BlockNoindex {
		t.Fatalf("err = %v, want a noindex block", got.err)
	}
	if files := entryFiles(t, dir); len(files) != 0 {
		t.Errorf("cache holds %d entr(ies) of a blocked page", len(files))
	}
}

func TestTDMRepServerErrorIsNoStatement(t *testing.T) {
	// Arrange
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/.well-known/tdmrep.json" {
			http.Error(w, "down", http.StatusInternalServerError)
			return
		}
		w.Write([]byte("[]"))
	}))
	defer srv.Close()

	// Act
	_, err := politeGetBody(context.Background(), newPoliteTransport(http.DefaultTransport), srv.URL+"/events")

	// Assert: unlike robots.txt, a broken tdmrep.json reserves nothing.
	if err != nil {
		t.Fatalf("err = %v, want none", err)
	}
}

func TestTDMRepCheckedOnRedirectTarget(t *testing.T) {
	// Arrange: /old is free but redirects into a reserved directory.
	var reached bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/tdmrep.json":
			w.Write([]byte(`[{"location":"/press/","tdm-reservation":1}]`))
		case "/old":
			http.Redirect(w, r, "/press/events", http.StatusFound)
		case "/press/events":
			reached = true
			w.Write([]byte("[]"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// Act
	_, err := politeGetBody(context.Background(), newPoliteTransport(http.DefaultTransport), srv.URL+"/old")

	// Assert: the target is requested (its header could still lift the
	// reservation), but its content is not used.
	if BlockReason(err) != BlockTDM || !reached {
		t.Errorf("err = %v, reached = %v; want a tdm block on the redirect target", err, reached)
	}
}
