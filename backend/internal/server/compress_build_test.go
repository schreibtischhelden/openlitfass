package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrecompressWritesGzipOnlyWhereItHelps(t *testing.T) {
	// Arrange + Act
	dir, _ := compressDir(t)

	// Assert
	for name, want := range map[string]bool{
		"index.html":       true,
		"data/events.json": true,
		"data/small.json":  false, // below compressMinSize
		"logo.png":         false, // not a text type
		"random.js":        false, // does not get smaller
	} {
		_, err := os.Stat(filepath.Join(dir, filepath.FromSlash(name)+".gz"))
		if got := err == nil; got != want {
			t.Errorf("%s.gz exists = %v, want %v", name, got, want)
		}
	}
	orig, err := os.Stat(filepath.Join(dir, "data", "events.json"))
	if err != nil {
		t.Fatal(err)
	}
	gz, err := os.Stat(filepath.Join(dir, "data", "events.json.gz"))
	if err != nil {
		t.Fatal(err)
	}
	if !gz.ModTime().Equal(orig.ModTime()) {
		t.Errorf("events.json.gz mtime %v, want the original's %v", gz.ModTime(), orig.ModTime())
	}
	leftovers, _ := filepath.Glob(filepath.Join(dir, "*", ".gz-*"))
	if len(leftovers) > 0 {
		t.Errorf("temporary files left: %v", leftovers)
	}
}

func TestRebuildPrecompressesTheBuild(t *testing.T) {
	// Arrange
	inst, web := testInstance(t)
	if err := os.WriteFile(filepath.Join(web, "js", "app.js"), []byte(strings.Repeat("// app\n", 500)), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public")}

	// Act
	if err := s.Rebuild(); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/js/app.js", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	s.Handler().ServeHTTP(rec, r)

	// Assert
	res := rec.Result()
	if res.Header.Get("Content-Encoding") != "gzip" {
		t.Errorf("Content-Encoding %q, want gzip", res.Header.Get("Content-Encoding"))
	}
	if cc := res.Header.Get("Cache-Control"); cc == "" {
		t.Error("cache headers missing on the gzip response")
	}
}
