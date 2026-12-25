package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openlitfass/backend/internal/settings"
)

// visitor is what a visitor sends when it opens an address.
var visitor = map[string]string{"Accept": "text/html,*/*;q=0.8"}

// errorSite serves a build in German and English. The function it returns sends
// a request and reads the answer.
func errorSite(t *testing.T) func(method, path string, header map[string]string) (*http.Response, string) {
	t.Helper()
	inst, webDir := scriptInstance(t)
	s := &Server{Instance: inst, WebDir: webDir, PublicDir: inst.Path("public"),
		Options: settings.SiteOptions{Language: "de", Languages: []string{"en"}}}
	if err := s.Rebuild(t.Context()); err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	return func(method, path string, header map[string]string) (*http.Response, string) {
		r := httptest.NewRequest(method, path, nil)
		for k, v := range header {
			r.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		body, _ := io.ReadAll(rec.Result().Body)
		return rec.Result(), string(body)
	}
}

func TestServeAnswersUnknownAddressesWithTheErrorPage(t *testing.T) {
	send := errorSite(t)
	for name, tt := range map[string]struct {
		path   string
		header map[string]string
		want   string // "" = no page
	}{
		"an event that is gone":        {"/termine/weg.html", visitor, `lang="de"`},
		"deep below the site":          {"/a/b/c/", visitor, `lang="de"`},
		"below another language":       {"/en/events/gone.html", visitor, `lang="en"`},
		"a language without a site":    {"/enx/a", visitor, `lang="de"`},
		"a file opened by a visitor":   {"/plakat.pdf", visitor, `lang="de"`},
		"a client that takes anything": {"/weg", nil, `lang="de"`},
		"data for a script":            {"/data/places.json", map[string]string{"Accept": "*/*"}, ""},
		"a page read by a script":      {"/embed-later.html", map[string]string{"Accept": "*/*", "Sec-Fetch-Dest": "empty"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			// Act
			r, body := send(http.MethodGet, tt.path, tt.header)

			// Assert
			if r.StatusCode != http.StatusNotFound {
				t.Errorf("status %d, want 404", r.StatusCode)
			}
			isPage := strings.Contains(body, "<html")
			if isPage != (tt.want != "") || !strings.Contains(body, tt.want) {
				t.Errorf("page %v, want one with %q", isPage, tt.want)
			}
			if vary := r.Header.Values("Vary"); len(vary) == 0 || vary[0] != "Accept" {
				t.Errorf("Vary %q, want Accept", vary)
			}
			if tt.want != "" && r.Header.Get("Cache-Control") != "no-cache" {
				t.Errorf("Cache-Control %q", r.Header.Get("Cache-Control"))
			}
		})
	}
}

func TestServeSendsTheErrorPageAsBuilt(t *testing.T) {
	send := errorSite(t)

	t.Run("the page is the file of the build", func(t *testing.T) {
		_, body := send(http.MethodGet, "/weg", visitor)
		_, file := send(http.MethodGet, "/404.html", visitor)

		if body != file || file == "" {
			t.Error("the answer differs from 404.html")
		}
	})
	t.Run("compressed for a client that accepts it", func(t *testing.T) {
		r, body := send(http.MethodGet, "/weg", map[string]string{"Accept": "text/html", "Accept-Encoding": "gzip"})
		_, file := send(http.MethodGet, "/404.html", visitor)

		if r.Header.Get("Content-Encoding") != "gzip" || string(gunzip(t, []byte(body))) != file {
			t.Errorf("Content-Encoding %q, or another page", r.Header.Get("Content-Encoding"))
		}
	})
	t.Run("HEAD has no body", func(t *testing.T) {
		r, body := send(http.MethodHead, "/weg", visitor)

		if r.StatusCode != http.StatusNotFound || body != "" || r.Header.Get("Content-Length") == "" {
			t.Errorf("status %d, %d bytes, Content-Length %q", r.StatusCode, len(body), r.Header.Get("Content-Length"))
		}
	})
}

func TestServeFileWithoutAnErrorPageAnswersPlainText(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html></html>"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Act
	r := serveReq(noListing{http.Dir(dir)}, http.MethodGet, "/weg", http.Header{"Accept": {"text/html"}})

	// Assert
	if r.StatusCode != http.StatusNotFound || !strings.HasPrefix(r.Header.Get("Content-Type"), "text/plain") {
		t.Errorf("status %d, Content-Type %q", r.StatusCode, r.Header.Get("Content-Type"))
	}
}
