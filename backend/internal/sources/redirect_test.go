package sources

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// fakeSites is a transport without a network: a URL that is a key answers
// with a redirect to its value, every other URL with 200. It records the
// requests it gets.
type fakeSites struct {
	redirects map[string]string

	mu       sync.Mutex
	requests []string
}

func (f *fakeSites) RoundTrip(req *http.Request) (*http.Response, error) {
	f.mu.Lock()
	f.requests = append(f.requests, req.URL.String())
	f.mu.Unlock()
	resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("ok")), Request: req}
	if target, ok := f.redirects[req.URL.String()]; ok {
		resp.StatusCode = http.StatusFound
		resp.Header.Set("Location", target)
	}
	return resp, nil
}

func (f *fakeSites) requested(url string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.requests {
		if r == url {
			return true
		}
	}
	return false
}

func TestRedirectsStayOnTheHost(t *testing.T) {
	tests := []struct {
		name      string
		start     string
		redirects map[string]string
		end       string // the last redirect target
		followed  bool
	}{
		{"same host", "http://kiez.example/feed",
			map[string]string{"http://kiez.example/feed": "http://kiez.example/events.ics"},
			"http://kiez.example/events.ics", true},
		{"relative target", "http://kiez.example/feed",
			map[string]string{"http://kiez.example/feed": "/events.ics"},
			"http://kiez.example/events.ics", true},
		{"host in another case", "http://kiez.example/feed",
			map[string]string{"http://kiez.example/feed": "http://KIEZ.Example/events.ics"},
			"http://KIEZ.Example/events.ics", true},
		{"same host, other port", "http://kiez.example/feed",
			map[string]string{"http://kiez.example/feed": "http://kiez.example:8080/events.ics"},
			"http://kiez.example:8080/events.ics", true},
		{"to the www. variant", "http://kiez.example/feed",
			map[string]string{"http://kiez.example/feed": "http://www.kiez.example/feed"},
			"http://www.kiez.example/feed", true},
		{"from the www. variant", "http://www.kiez.example/feed",
			map[string]string{"http://www.kiez.example/feed": "http://kiez.example/feed"},
			"http://kiez.example/feed", true},
		{"http to https", "http://kiez.example/feed",
			map[string]string{"http://kiez.example/feed": "https://kiez.example/feed"},
			"https://kiez.example/feed", true},
		{"http to https on the www. variant", "http://kiez.example/feed",
			map[string]string{"http://kiez.example/feed": "https://www.kiez.example/feed"},
			"https://www.kiez.example/feed", true},
		{"to www. and back", "http://kiez.example/feed",
			map[string]string{
				"http://kiez.example/feed":      "https://www.kiez.example/feed",
				"https://www.kiez.example/feed": "https://kiez.example/events.ics",
			},
			"https://kiez.example/events.ics", true},
		{"https to http", "https://kiez.example/feed",
			map[string]string{"https://kiez.example/feed": "http://kiez.example/feed"},
			"http://kiez.example/feed", false},
		{"https to http after an upgrade", "http://kiez.example/feed",
			map[string]string{
				"http://kiez.example/feed":  "https://kiez.example/feed",
				"https://kiez.example/feed": "http://www.kiez.example/feed",
			},
			"http://www.kiez.example/feed", false},
		{"other host", "https://kiez.example/feed",
			map[string]string{"https://kiez.example/feed": "https://other.example/events.ics"},
			"https://other.example/events.ics", false},
		{"other subdomain", "https://kiez.example/feed",
			map[string]string{"https://kiez.example/feed": "https://cdn.kiez.example/events.ics"},
			"https://cdn.kiez.example/events.ics", false},
		{"host that only ends alike", "https://kiez.example/feed",
			map[string]string{"https://kiez.example/feed": "https://wwwkiez.example/events.ics"},
			"https://wwwkiez.example/events.ics", false},
		{"other host behind the www. variant", "http://kiez.example/feed",
			map[string]string{
				"http://kiez.example/feed":     "http://www.kiez.example/feed",
				"http://www.kiez.example/feed": "http://www.www.kiez.example/feed",
			},
			"http://www.www.kiez.example/feed", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			sites := &fakeSites{redirects: tt.redirects}
			client := &http.Client{Transport: sites, CheckRedirect: checkRedirect}

			// Act
			resp, err := client.Get(tt.start)
			if err == nil {
				_ = resp.Body.Close()
			}

			// Assert
			if tt.followed {
				if err != nil || !sites.requested(tt.end) {
					t.Fatalf("err = %v, %s requested = %v; want the redirect followed", err, tt.end, sites.requested(tt.end))
				}
				return
			}
			var off *OffHostError
			if !errors.As(err, &off) || off.Kind != "redirect" || off.Target != tt.end {
				t.Fatalf("err = %v, want an OffHostError for the redirect to %s", err, tt.end)
			}
			if !strings.Contains(err.Error(), tt.end) {
				t.Errorf("error %q doesn't name the target %s", err, tt.end)
			}
			if sites.requested(tt.end) {
				t.Errorf("%s was requested", tt.end)
			}
			if BlockReason(err) != "" {
				t.Errorf("BlockReason = %q; a refused redirect is a failure, not a publisher's opt-out", BlockReason(err))
			}
		})
	}
}

func TestRedirectLoopStopsAfterTenHops(t *testing.T) {
	// Arrange
	sites := &fakeSites{redirects: map[string]string{
		"http://kiez.example/a": "http://kiez.example/b",
		"http://kiez.example/b": "http://kiez.example/a",
	}}
	client := &http.Client{Transport: sites, CheckRedirect: checkRedirect}

	// Act
	resp, err := client.Get("http://kiez.example/a")
	if err == nil {
		_ = resp.Body.Close()
	}

	// Assert
	if err == nil || !strings.Contains(err.Error(), "stopped after 10 redirects") || len(sites.requests) != maxRedirects {
		t.Fatalf("err = %v after %d requests, want a stop after %d", err, len(sites.requests), maxRedirects)
	}
}

// otherHost is srv's URL under another host name: the test servers listen
// on 127.0.0.1, so "localhost" is a second host on the same port.
func otherHost(srv *httptest.Server) string {
	return strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
}

func TestSourceFailsOnRedirectToAnotherHost(t *testing.T) {
	// Arrange
	var reached atomic.Bool
	var srv *httptest.Server
	srv = publisher(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/events.json" {
			http.Redirect(w, r, otherHost(srv)+"/elsewhere.json", http.StatusMovedPermanently)
			return
		}
		reached.Store(true)
	})

	// Act
	evs, err := NewJSONSource(jsonCfg(srv.URL + "/events.json")).Fetch(context.Background())

	// Assert
	var off *OffHostError
	if !errors.As(err, &off) || len(evs) != 0 || reached.Load() {
		t.Fatalf("err = %v, events = %d, target requested = %v; want the redirect refused", err, len(evs), reached.Load())
	}
	if want := otherHost(srv) + "/elsewhere.json"; off.Target != want || !strings.Contains(err.Error(), want) {
		t.Errorf("error %q doesn't name the target %s", err, want)
	}
}

func TestNextPathToAnotherHostIsNotRequested(t *testing.T) {
	// Arrange
	var reached atomic.Bool
	var srv *httptest.Server
	srv = publisher(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/events.json" {
			reached.Store(true)
			return
		}
		fmt.Fprintf(w, `{"next":%q,"events":[{"id":"1","title":"First page","start":"%s 10:00:00"}]}`,
			otherHost(srv)+"/page2.json", day(1))
	})
	logged := captureLog(t)

	// Act
	evs, err := NewJSONSource(jsonCfg(srv.URL + "/events.json")).Fetch(context.Background())

	// Assert: the first page is kept, as for any later page that fails.
	if err != nil || len(evs) != 1 || reached.Load() {
		t.Fatalf("err = %v, events = %d, next page requested = %v; want only the first page", err, len(evs), reached.Load())
	}
	if !strings.Contains(logged.String(), otherHost(srv)+"/page2.json") {
		t.Errorf("log = %q, want a line that names the next page", logged.String())
	}
}

func TestCollectedLinkToAnotherHostIsNotRequested(t *testing.T) {
	// Arrange
	var reached atomic.Bool
	var srv *httptest.Server
	srv = publisher(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/list" {
			reached.Store(true)
			return
		}
		fmt.Fprintf(w, `<html><body><a class="more" href="%s/detail">1</a></body></html>`, otherHost(srv))
	})
	cfg := stepConfig(t, `{
  "type": "html",
  "steps": [{
    "url": "`+srv.URL+`/list",
    "collect": { "links": { "selector": "a.more", "attr": "href" } }
  }],
  "url": "{item}",
  "forEach": { "var": "links" },`+widgetItemFields+`
}`)
	captureLog(t)

	// Act
	evs, err := newStepSource(cfg, newTypedSource).Fetch(context.Background())

	// Assert
	var off *OffHostError
	if !errors.As(err, &off) || off.Kind != "collected link" || len(evs) != 0 || reached.Load() {
		t.Fatalf("err = %v, events = %d, link requested = %v; want the collected link refused", err, len(evs), reached.Load())
	}
	if want := otherHost(srv) + "/detail"; off.Target != want {
		t.Errorf("target = %q, want %q", off.Target, want)
	}
}

func TestRobotsAndTDMRepRedirectsToAnotherHostAreNotFollowed(t *testing.T) {
	// Arrange: both files redirect to another host, where they would
	// forbid the request.
	var elsewhere, reached atomic.Bool
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			http.Redirect(w, r, otherHost(srv)+"/elsewhere/robots.txt", http.StatusFound)
		case "/.well-known/tdmrep.json":
			http.Redirect(w, r, otherHost(srv)+"/elsewhere/tdmrep.json", http.StatusFound)
		case "/elsewhere/robots.txt":
			elsewhere.Store(true)
			_, _ = w.Write([]byte("User-agent: *\nDisallow: /\n"))
		case "/elsewhere/tdmrep.json":
			elsewhere.Store(true)
			_, _ = w.Write([]byte(`[{"location":"/","tdm-reservation":1}]`))
		default:
			reached.Store(true)
		}
	}))
	defer srv.Close()

	// Act
	err := politeGet(context.Background(), newPoliteTransport(http.DefaultTransport), srv.URL+"/events")

	// Assert: a redirect that is not followed counts as "no file".
	if err != nil || !reached.Load() || elsewhere.Load() {
		t.Fatalf("err = %v, request made = %v, other host requested = %v; want true, false", err, reached.Load(), elsewhere.Load())
	}
}

func TestRobotsRedirectOnTheHostIsFollowed(t *testing.T) {
	// Arrange
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			http.Redirect(w, r, "/static/robots.txt", http.StatusFound)
		case "/static/robots.txt":
			_, _ = w.Write([]byte("User-agent: *\nDisallow: /\n"))
		case "/.well-known/tdmrep.json":
			http.NotFound(w, r)
		default:
			t.Errorf("request to %s despite the disallow", r.URL.Path)
		}
	}))
	defer srv.Close()

	// Act
	err := politeGet(context.Background(), newPoliteTransport(http.DefaultTransport), srv.URL+"/events")

	// Assert
	if BlockReason(err) != BlockRobots {
		t.Fatalf("err = %v, want a robots block", err)
	}
}
