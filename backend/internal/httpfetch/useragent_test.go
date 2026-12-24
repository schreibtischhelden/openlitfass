package httpfetch

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestBuildUserAgent(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, version, contact, want string
	}{
		{"version and contact", "v0.9.0", "https://weissens.ee", "openLitfass/0.9.0 (+https://openlitfass.org; +https://weissens.ee)"},
		{"no contact", "0.9.0", "", "openLitfass/0.9.0 (+https://openlitfass.org)"},
		{"no version", "", "", "openLitfass/dev (+https://openlitfass.org)"},
		{"contact trimmed", "dev", " mailto:a@b.example\r\n", "openLitfass/dev (+https://openlitfass.org; +mailto:a@b.example)"},
		{"refused contact left out", "dev", "Mozilla/5.0 (X11)", "openLitfass/dev (+https://openlitfass.org)"},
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

func TestCheckContact(t *testing.T) {
	t.Parallel()
	longest := "https://example.org/" + strings.Repeat("a", maxContactLength-len("https://example.org/"))
	tests := []struct {
		name, contact string
		ok            bool
	}{
		{"https", "https://weissens.ee", true},
		{"http with port, path and query", "http://example.org:8080/about?x=1#contact", true},
		{"upper-case scheme", "HTTPS://example.org", true},
		{"international domain", "https://weißensee.example", true},
		{"mailto", "mailto:betrieb@example.org", true},
		{"mailto with subject", "mailto:a@example.org?subject=crawler", true},
		{"longest", longest, true},
		{"overlong", longest + "a", false},
		{"empty", "", false},
		{"browser token", "Mozilla/5.0 (X11)", false},
		{"browser token without spaces", "Mozilla/5.0", false},
		{"URL with spaces", "https://example.org Mozilla/5.0", false},
		{"no-break space", "https://example.org/\u00a0x", false},
		{"line break", "https://example.org/\r\nX-A:b", false},
		{"zero-width space", "https://example.org/\u200bx", false},
		{"brackets", "https://example.org/(x)", false},
		{"IPv6 literal", "http://[2001:db8::1]/", false},
		{"semicolon", "https://example.org/;x", false},
		{"backslash", `https://example.org/\`, false},
		{"javascript", "javascript:alert", false},
		{"other scheme", "ftp://example.org", false},
		{"no scheme", "example.org", false},
		{"bare e-mail address", "betrieb@example.org", false},
		{"no host", "https://", false},
		{"port only", "https://:80", false},
		{"user information", "https://user:secret@example.org", false},
		{"mailto without @", "mailto:betrieb", false},
		{"mailto without domain", "mailto:betrieb@", false},
		{"mailto without mailbox", "mailto:@example.org", false},
		{"mailto with slashes", "mailto://a@example.org", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			err := CheckContact(tt.contact)

			// Assert
			if (err == nil) != tt.ok {
				t.Errorf("CheckContact(%q) = %v, want accepted %t", tt.contact, err, tt.ok)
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
