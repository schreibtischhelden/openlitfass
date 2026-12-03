package sources

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/mapping"
)

func TestBuildUserAgent(t *testing.T) {
	tests := []struct {
		name, version, contact, want string
	}{
		{"version and contact", "v0.9.0", "https://weissens.ee", "openLitfass/0.9.0 (+https://openlitfass.org; +https://weissens.ee)"},
		{"no contact", "0.9.0", "", "openLitfass/0.9.0 (+https://openlitfass.org)"},
		{"no version", "", "", "openLitfass/dev (+https://openlitfass.org)"},
		{"contact cleaned", "dev", " mailto:a@b.example\r\n(x); ", "openLitfass/dev (+https://openlitfass.org; +mailto:a@b.examplex)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			got := buildUserAgent(tt.version, tt.contact)

			// Assert
			if got != tt.want {
				t.Errorf("buildUserAgent(%q, %q) = %q, want %q", tt.version, tt.contact, got, tt.want)
			}
		})
	}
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

func TestEverySourceTypeSendsTheUserAgent(t *testing.T) {
	SetUserAgent("1.2.3", "https://instance.example")
	t.Cleanup(func() { SetUserAgent("", "") })
	want := "openLitfass/1.2.3 (+https://openlitfass.org; +https://instance.example)"
	rec := newUARecorder(t, "")
	m := &mapping.SourceMapping{Title: mapping.FieldRule{Path: "title"}}

	tests := []struct {
		name  string
		path  string
		fetch func(ctx context.Context) error
	}{
		{"rss", "/rss", func(ctx context.Context) error {
			_, err := NewRSSSource(config.SourceConfig{Name: "rss", URL: rec.URL + "/rss", Mapping: m}).Fetch(ctx)
			return err
		}},
		{"json", "/json", func(ctx context.Context) error {
			_, err := NewJSONSource(config.SourceConfig{Name: "json", URL: rec.URL + "/json", Mapping: m}).Fetch(ctx)
			return err
		}},
		{"html", "/html", func(ctx context.Context) error {
			_, err := NewHTMLSource(config.SourceConfig{Name: "html", URL: rec.URL + "/html", ItemSelector: "div", Mapping: m}).Fetch(ctx)
			return err
		}},
		{"ical", "/ical", func(ctx context.Context) error {
			_, err := NewICalSource(config.SourceConfig{Name: "ical", URL: rec.URL + "/ical"}).Fetch(ctx)
			return err
		}},
		{"wcs", "/wp-admin/admin-ajax.php", func(ctx context.Context) error {
			_, err := NewWCSSource(config.SourceConfig{Name: "wcs", URL: rec.URL}).Fetch(ctx)
			return err
		}},
		{"step", "/step", func(ctx context.Context) error {
			_, err := fetchBody(ctx, rec.URL+"/step", "text/html")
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

// get makes a GET request through a fresh politeTransport.
func politeGet(ctx context.Context, tr *politeTransport, url string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := (&http.Client{Transport: tr}).Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

func TestRobotsTxtRules(t *testing.T) {
	tests := []struct {
		name    string
		robots  string
		path    string
		blocked bool
	}{
		{"no robots.txt (404)", "", "/events", false},
		{"disallowed for our token", "User-agent: openLitfass\nDisallow: /events\n", "/events", true},
		{"token matches case-insensitively", "User-agent: OPENLITFASS\nDisallow: /\n", "/events", true},
		{"other path allowed", "User-agent: openLitfass\nDisallow: /private\n", "/events", false},
		{"falls back to *", "User-agent: *\nDisallow: /\n", "/events", true},
		{"own group wins over *", "User-agent: *\nDisallow: /\n\nUser-agent: openLitfass\nAllow: /\n", "/events", false},
		{"other bots only", "User-agent: SomeBot\nDisallow: /\n", "/events", false},
		{"longest match wins", "User-agent: *\nDisallow: /events\nAllow: /events/public\n", "/events/public/1", false},
		{"query string is part of the path", "User-agent: *\nDisallow: /*?page=\n", "/events?page=2", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			rec := newUARecorder(t, tt.robots)
			tr := newPoliteTransport(http.DefaultTransport)

			// Act
			err := politeGet(context.Background(), tr, rec.URL+tt.path)

			// Assert
			gotBlocked := BlockReason(err) == BlockRobots
			if gotBlocked != tt.blocked {
				t.Fatalf("blocked = %v (err %v), want %v", gotBlocked, err, tt.blocked)
			}
			if tt.blocked && rec.hit(strings.SplitN(tt.path, "?", 2)[0]) {
				t.Errorf("blocked request reached the server")
			}
			if !tt.blocked && err != nil {
				t.Errorf("unexpected error: %v", err)
			}
		})
	}
}

func TestRobotsTxtServerErrorBlocksEverything(t *testing.T) {
	// Arrange
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		t.Errorf("request to %s despite robots.txt 503", r.URL.Path)
	}))
	defer srv.Close()

	// Act
	err := politeGet(context.Background(), newPoliteTransport(http.DefaultTransport), srv.URL+"/events")

	// Assert
	var blocked *BlockedError
	if !errors.As(err, &blocked) || blocked.Reason != BlockRobots {
		t.Fatalf("err = %v, want a robots BlockedError", err)
	}
	if !strings.Contains(blocked.Detail, "503") {
		t.Errorf("detail %q doesn't name the status", blocked.Detail)
	}
}

func TestRobotsTxtUnreachableBlocks(t *testing.T) {
	// Arrange: a host that no longer answers.
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL + "/events"
	srv.Close()

	// Act
	err := politeGet(context.Background(), newPoliteTransport(http.DefaultTransport), url)

	// Assert
	if BlockReason(err) != BlockRobots {
		t.Fatalf("err = %v, want a robots BlockedError", err)
	}
}

func TestRobotsTxtCancelledContextIsNoBlock(t *testing.T) {
	// Arrange
	rec := newUARecorder(t, "")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	// Act
	err := politeGet(ctx, newPoliteTransport(http.DefaultTransport), rec.URL+"/events")

	// Assert: the source ran out of time, the site said nothing.
	if err == nil || BlockReason(err) != "" {
		t.Fatalf("err = %v, want a plain context error", err)
	}
}

func TestRobotsTxtIsCachedPerOrigin(t *testing.T) {
	// Arrange
	var robotsHits int
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			mu.Lock()
			robotsHits++
			mu.Unlock()
			w.Write([]byte("User-agent: *\nAllow: /\n"))
		}
	}))
	defer srv.Close()
	tr := newPoliteTransport(http.DefaultTransport)
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	tr.robots.now = func() time.Time { return now }

	// Act
	for _, p := range []string{"/a", "/b", "/c"} {
		if err := politeGet(context.Background(), tr, srv.URL+p); err != nil {
			t.Fatal(err)
		}
	}
	first := robotsHits
	now = now.Add(robotsTTL + time.Minute)
	if err := politeGet(context.Background(), tr, srv.URL+"/d"); err != nil {
		t.Fatal(err)
	}

	// Assert
	if first != 1 || robotsHits != 2 {
		t.Errorf("robots.txt fetched %d times for 3 requests, %d after expiry; want 1, 2", first, robotsHits)
	}
}

func TestRobotsTxtCheckedOnRedirectTarget(t *testing.T) {
	// Arrange: /old is allowed but redirects into a disallowed path.
	var reached bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			w.Write([]byte("User-agent: *\nDisallow: /private\n"))
		case "/.well-known/tdmrep.json":
			http.NotFound(w, r)
		case "/old":
			http.Redirect(w, r, "/private/events", http.StatusFound)
		default:
			reached = true
		}
	}))
	defer srv.Close()

	// Act
	err := politeGet(context.Background(), newPoliteTransport(http.DefaultTransport), srv.URL+"/old")

	// Assert
	if BlockReason(err) != BlockRobots || reached {
		t.Errorf("err = %v, reached = %v; want a robots block before the redirect target", err, reached)
	}
}

func TestIgnoreRobotsSkipsTheCheck(t *testing.T) {
	// Arrange
	rec := newUARecorder(t, "User-agent: *\nDisallow: /\n")
	src := withIgnoreRobots(NewJSONSource(config.SourceConfig{Name: "allowed", URL: rec.URL + "/events", Mapping: &mapping.SourceMapping{}}))

	// Act
	_, err := src.Fetch(context.Background())

	// Assert
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if !rec.hit("/events") || rec.hit("/robots.txt") {
		t.Errorf("events requested = %v, robots.txt requested = %v; want true, false", rec.hit("/events"), rec.hit("/robots.txt"))
	}
}

func TestBlockedSourceReportsTheReason(t *testing.T) {
	// Arrange
	rec := newUARecorder(t, "User-agent: openLitfass\nDisallow: /\n")
	src := NewJSONSource(config.SourceConfig{Name: "closed", URL: rec.URL + "/events", Mapping: &mapping.SourceMapping{}})

	// Act
	_, err := src.Fetch(context.Background())

	// Assert
	if BlockReason(err) != BlockRobots {
		t.Fatalf("err = %v, want reason %q", err, BlockRobots)
	}
	if rec.hit("/events") {
		t.Error("blocked request reached the server")
	}
}
