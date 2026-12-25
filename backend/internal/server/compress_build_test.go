package server

import (
	"bytes"
	"fmt"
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
	// The compressor is shared between files: each one must still hold
	// exactly its own original.
	for _, name := range []string{"index.html", "data/events.json"} {
		p := filepath.Join(dir, filepath.FromSlash(name))
		want, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		gz, err := os.ReadFile(p + ".gz")
		if err != nil {
			t.Fatal(err)
		}
		if got := gunzip(t, gz); !bytes.Equal(got, want) {
			t.Errorf("%s.gz does not decompress to %s", name, name)
		}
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
	if err := s.Rebuild(t.Context()); err != nil {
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

// BenchmarkPrecompress compresses a synthetic build: a few hundred small
// HTML and JSON files, roughly the mix of a real instance.
func BenchmarkPrecompress(b *testing.B) {
	dir := b.TempDir()
	for i := range 200 {
		var page, data strings.Builder
		page.WriteString("<!doctype html><html lang=\"de\"><body><ul>\n")
		data.WriteString("[\n")
		for j := range 40 {
			fmt.Fprintf(&page, "<li><a href=\"/events/%d-%d/\">Konzert %d in Raum %d</a></li>\n", i, j, i*j, j%7)
			fmt.Fprintf(&data, "{\"id\":\"%d-%d\",\"title\":\"Konzert %d\",\"place\":\"Raum %d\"},\n", i, j, i*j, j%7)
		}
		page.WriteString("</ul></body></html>\n")
		data.WriteString("{}]\n")
		for name, content := range map[string]string{
			fmt.Sprintf("page%03d.html", i): page.String(),
			fmt.Sprintf("data%03d.json", i): data.String(),
		} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
				b.Fatal(err)
			}
		}
	}

	b.ReportAllocs()
	for b.Loop() {
		if err := precompress(b.Context(), dir); err != nil {
			b.Fatal(err)
		}
	}
}
