package sources

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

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
