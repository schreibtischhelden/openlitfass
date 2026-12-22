package httpfetch

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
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
	t.Parallel()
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
	t.Parallel()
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
			_, err := politeGetBody(AsHTMLPage(context.Background()), newPoliteTransport(http.DefaultTransport), srv.URL+"/events")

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
	t.Parallel()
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

func TestHeadScanKeepsTheWholePage(t *testing.T) {
	t.Parallel()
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

func TestOptOutOnNotModifiedBlocksTheCachedPage(t *testing.T) {
	t.Parallel()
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
	cache := useCache(t, dir)
	if got := cachedGet(t, newCachingClient(cache), srv.URL+"/events"); got.err != nil {
		t.Fatal(got.err)
	}
	mu.Lock()
	reserved = true
	mu.Unlock()

	// Act
	got := cachedGet(t, newCachingClient(cache), srv.URL+"/events")

	// Assert
	if BlockReason(got.err) != BlockTDM {
		t.Fatalf("err = %v, want a tdm block", got.err)
	}
	if files := entryFiles(t, dir); len(files) != 0 {
		t.Errorf("cache still holds %d entr(ies) of the blocked page", len(files))
	}
}

func TestBlockedResponseIsNotCached(t *testing.T) {
	t.Parallel()
	// Arrange
	srv := optOutSite{header: hdr("ETag", `"v1"`, "X-Robots-Tag", "openlitfass: noindex")}.start(t)
	dir := t.TempDir()
	cache := useCache(t, dir)

	// Act
	got := cachedGet(t, newCachingClient(cache), srv.URL+"/events")

	// Assert
	if BlockReason(got.err) != BlockNoindex {
		t.Fatalf("err = %v, want a noindex block", got.err)
	}
	if files := entryFiles(t, dir); len(files) != 0 {
		t.Errorf("cache holds %d entr(ies) of a blocked page", len(files))
	}
}

// FuzzScanHead feeds arbitrary HTML to the head scan. It must not panic,
// and the page must reach the source unchanged.
func FuzzScanHead(f *testing.F) {
	f.Add(htmlPage(`<meta name="robots" content="noindex, follow"><meta name="tdm-reservation" content="1">`))
	f.Add(`<meta name="openLitfass" content="NOAI"><meta name=robots content=>` + "<body>x")
	f.Add(`<head><meta name="tdm-reservation"></head><meta name="robots" content="noindex">`)
	f.Add(`<meta name`)
	f.Add("")
	f.Fuzz(func(t *testing.T, page string) {
		resp := &http.Response{Body: io.NopCloser(strings.NewReader(page))}
		scanHead(resp)
		got, err := io.ReadAll(resp.Body)
		if err != nil || string(got) != page {
			t.Errorf("body after scanHead differs (err %v): got %d bytes, want %d", err, len(got), len(page))
		}
	})
}
