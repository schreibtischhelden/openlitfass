package httpfetch

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestBuildUserAgent(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, version, contact, want string
	}{
		{"version and contact", "v0.9.0", "https://termine.musterstadt.test", "openLitfass/0.9.0 (+https://openlitfass.org; +https://termine.musterstadt.test)"},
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
