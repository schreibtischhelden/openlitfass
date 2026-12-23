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

func TestRevisitAfterRebuildGets304ForCopiedFiles(t *testing.T) {
	// Arrange: an asset large enough to be precompressed.
	inst, web := testInstance(t)
	app := filepath.Join(web, "js", "app.js")
	if err := os.WriteFile(app, []byte(strings.Repeat("// app\n", 1000)), 0o644); err != nil {
		t.Fatal(err)
	}
	mod := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(app, mod, mod); err != nil {
		t.Fatal(err)
	}
	s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public")}
	h := s.Handler()

	for _, encoding := range []string{"", "gzip"} {
		if err := s.Rebuild(); err != nil {
			t.Fatal(err)
		}
		fetch := func(since string) (*http.Response, int) {
			req := httptest.NewRequest(http.MethodGet, "/js/app.js", nil)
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
			return res, len(body)
		}
		first, sent := fetch("")

		// Act: a rebuild of the same input, then a revisit.
		if err := s.Rebuild(); err != nil {
			t.Fatal(err)
		}
		again, resent := fetch(first.Header.Get("Last-Modified"))

		// Assert
		t.Logf("encoding %q: first visit %d bytes, revisit %d with %d bytes", encoding, sent, again.StatusCode, resent)
		if got := first.Header.Get("Content-Encoding"); got != encoding {
			t.Errorf("Content-Encoding = %q, want %q", got, encoding)
		}
		if got, want := again.Header.Get("Last-Modified"), mod.Format(http.TimeFormat); got != want {
			t.Errorf("encoding %q: Last-Modified = %q, want %q", encoding, got, want)
		}
		if again.StatusCode != http.StatusNotModified {
			t.Errorf("encoding %q: revisit = %d, want 304", encoding, again.StatusCode)
		}
	}
}
