package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// revisit requests path as a client that already has a copy from since (""
// for a first visit).
func revisit(t *testing.T, h http.Handler, path, encoding, since string) (*http.Response, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Accept-Encoding", encoding)
	if since != "" {
		req.Header.Set("If-Modified-Since", since)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	res := rec.Result()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, string(body)
}

func writeAt(t *testing.T, path, content string, mod time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mod, mod); err != nil {
		t.Fatal(err)
	}
}

// ageBuild dates a file of the live build back, as if the build were old.
func ageBuild(t *testing.T, s *Server, name string, mod time.Time) {
	t.Helper()
	for _, p := range []string{name, name + ".gz"} {
		err := os.Chtimes(filepath.Join(*s.current.Load(), filepath.FromSlash(p)), mod, mod)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
}

func rebuild(t *testing.T, s *Server) {
	t.Helper()
	if err := s.Rebuild(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestRevisitAfterRebuildGets304ForUnchangedFiles(t *testing.T) {
	// Arrange: an asset large enough to be precompressed.
	inst, web := testInstance(t)
	writeAt(t, filepath.Join(web, "js", "app.js"), strings.Repeat("// app\n", 1000), time.Now())
	s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public")}
	h := s.Handler()
	old := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	for _, encoding := range []string{"", "gzip"} {
		rebuild(t, s)
		ageBuild(t, s, "js/app.js", old)
		first, sent := revisit(t, h, "/js/app.js", encoding, "")

		// Act
		rebuild(t, s)
		again, resent := revisit(t, h, "/js/app.js", encoding, first.Header.Get("Last-Modified"))

		// Assert
		t.Logf("encoding %q: first visit %d bytes, revisit %d with %d bytes", encoding, len(sent), again.StatusCode, len(resent))
		if got := first.Header.Get("Content-Encoding"); got != encoding {
			t.Errorf("Content-Encoding = %q, want %q", got, encoding)
		}
		if got, want := again.Header.Get("Last-Modified"), old.Format(http.TimeFormat); got != want {
			t.Errorf("encoding %q: Last-Modified = %q, want %q", encoding, got, want)
		}
		if again.StatusCode != http.StatusNotModified {
			t.Errorf("encoding %q: revisit = %d, want 304", encoding, again.StatusCode)
		}
	}
}

// A changed file must be sent again, also when its source is older than the
// one of the previous build.
func TestRevisitGetsChangedFileWithOlderSource(t *testing.T) {
	long := func(line string) string { return strings.Repeat(line, 1000) }
	older := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name   string
		change func(t *testing.T, core, override string)
		want   string
	}{
		{"override removed", func(t *testing.T, _, override string) {
			if err := os.Remove(override); err != nil {
				t.Fatal(err)
			}
		}, long("// core\n")},
		{"older version restored", func(t *testing.T, _, override string) {
			writeAt(t, override, long("// back\n"), older)
		}, long("// back\n")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			inst, web := testInstance(t)
			core := filepath.Join(web, "js", "app.js")
			override := filepath.Join(inst.SiteDir(), "js", "app.js")
			writeAt(t, core, long("// core\n"), older)
			writeAt(t, override, long("// mine\n"), time.Now())
			s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public")}
			h := s.Handler()
			rebuild(t, s)
			first, _ := revisit(t, h, "/js/app.js", "", "")

			// Act: rebuilt at once, so possibly within the same second.
			tt.change(t, core, override)
			rebuild(t, s)
			again, body := revisit(t, h, "/js/app.js", "", first.Header.Get("Last-Modified"))

			// Assert
			if again.StatusCode != http.StatusOK || body != tt.want {
				t.Errorf("revisit = %d with %.8q, want 200 with %.8q", again.StatusCode, body, tt.want)
			}
		})
	}
}
