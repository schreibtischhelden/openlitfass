package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandlerRejectsOtherMethods(t *testing.T) {
	inst, web := testInstance(t)
	s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public")}
	if err := s.Rebuild(t.Context()); err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch, http.MethodOptions} {
		for _, p := range []string{"/", "/healthz", "/nope"} {
			// Act
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(m, p, nil))

			// Assert
			if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET, HEAD" {
				t.Errorf("%s %s: status %d, Allow %q; want 405, \"GET, HEAD\"", m, p, rec.Code, rec.Header().Get("Allow"))
			}
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodHead, "/", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("HEAD /: status %d, want 200", rec.Code)
	}
}

func TestHandlerLongPaths(t *testing.T) {
	inst, web := testInstance(t)
	s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public")}
	if err := s.Rebuild(t.Context()); err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	for _, tc := range []struct {
		path string
		want int
	}{
		{"/" + strings.Repeat("a", maxPathLen), http.StatusRequestURITooLong},
		{"/" + strings.Repeat("a/", 500_000), http.StatusRequestURITooLong},
		// Within maxPathLen, but one segment above the file system's
		// limit (255 bytes on Linux): 404, not 500.
		{"/" + strings.Repeat("a", 300), http.StatusNotFound},
		{"/data/" + strings.Repeat("b", 1000) + ".json", http.StatusNotFound},
	} {
		if r := get(t, h, tc.path); r.StatusCode != tc.want {
			t.Errorf("path of %d bytes: status %d, want %d", len(tc.path), r.StatusCode, tc.want)
		}
	}
}
