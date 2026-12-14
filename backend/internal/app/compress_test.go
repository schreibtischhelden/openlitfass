package app

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// compressDir writes a small build with files on both sides of the
// thresholds and runs precompress on it.
func compressDir(t *testing.T) (string, map[string][]byte) {
	t.Helper()
	dir := t.TempDir()
	big := []byte(`{"events":[` + strings.Repeat(`{"title":"Lesung im Hof"},`, 200) + `{}]}`)
	files := map[string][]byte{
		"index.html":       []byte("<html>" + strings.Repeat("<p>Veranstaltung</p>", 100) + "</html>"),
		"data/events.json": big,
		"data/small.json":  []byte(`{"events":[]}`),
		"logo.png":         make([]byte, 4096),
		"random.js":        randomBytes(4096),
	}
	for name, data := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := precompress(dir); err != nil {
		t.Fatal(err)
	}
	return dir, files
}

// randomBytes returns data gzip cannot shrink.
func randomBytes(n int) []byte {
	b := make([]byte, n)
	x := uint32(2463534242)
	for i := range b {
		x ^= x << 13
		x ^= x >> 17
		x ^= x << 5
		b[i] = byte(x)
	}
	return b
}

func serveReq(root http.FileSystem, method, path string, header http.Header) *http.Response {
	rec := httptest.NewRecorder()
	r := httptest.NewRequest(method, path, nil)
	for k, v := range header {
		r.Header[k] = v
	}
	serveFile(rec, r, root)
	return rec.Result()
}

func gunzip(t *testing.T, b []byte) []byte {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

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

func TestServeFileSendsGzipToClientsThatAcceptIt(t *testing.T) {
	// Arrange
	dir, files := compressDir(t)
	root := noListing{http.Dir(dir)}

	// Act
	r := serveReq(root, http.MethodGet, "/data/events.json", http.Header{"Accept-Encoding": {"br, gzip;q=0.8"}})
	body, _ := io.ReadAll(r.Body)

	// Assert
	if r.StatusCode != http.StatusOK || r.Header.Get("Content-Encoding") != "gzip" {
		t.Fatalf("status %d, Content-Encoding %q; want 200, gzip", r.StatusCode, r.Header.Get("Content-Encoding"))
	}
	if ct := r.Header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type %q, want the original's", ct)
	}
	if v := r.Header.Get("Vary"); v != "Accept-Encoding" {
		t.Errorf("Vary %q", v)
	}
	if cl := r.Header.Get("Content-Length"); cl != "" && cl != strconv.Itoa(len(body)) {
		t.Errorf("Content-Length %s, body %d bytes", cl, len(body))
	}
	if r.Header.Get("Last-Modified") == "" {
		t.Error("no Last-Modified")
	}
	if !bytes.Equal(gunzip(t, body), files["data/events.json"]) {
		t.Error("decompressed body differs from the original")
	}
}

func TestServeFileSendsIdentityOtherwise(t *testing.T) {
	dir, files := compressDir(t)
	root := noListing{http.Dir(dir)}
	for name, ae := range map[string][]string{
		"no header":  nil,
		"gzip q=0":   {"gzip;q=0, br"},
		"star q=0":   {"*;q=0"},
		"other only": {"br, zstd"},
	} {
		t.Run(name, func(t *testing.T) {
			// Arrange
			h := http.Header{}
			if ae != nil {
				h["Accept-Encoding"] = ae
			}

			// Act
			r := serveReq(root, http.MethodGet, "/data/events.json", h)
			body, _ := io.ReadAll(r.Body)

			// Assert
			if r.Header.Get("Content-Encoding") != "" || !bytes.Equal(body, files["data/events.json"]) {
				t.Errorf("Content-Encoding %q; want the uncompressed file", r.Header.Get("Content-Encoding"))
			}
			// The identity response varies too: a cache must not hand it
			// to a client that accepts gzip, nor the other way round.
			if v := r.Header.Get("Vary"); v != "Accept-Encoding" {
				t.Errorf("Vary %q", v)
			}
		})
	}
}

func TestServeFileLeavesFilesWithoutGzipAlone(t *testing.T) {
	// Arrange
	dir, _ := compressDir(t)
	root := noListing{http.Dir(dir)}

	// Act
	r := serveReq(root, http.MethodGet, "/data/small.json", http.Header{"Accept-Encoding": {"gzip"}})

	// Assert
	if r.Header.Get("Content-Encoding") != "" || r.Header.Get("Vary") != "" {
		t.Errorf("Content-Encoding %q, Vary %q; want neither", r.Header.Get("Content-Encoding"), r.Header.Get("Vary"))
	}
}

func TestServeFileDirectoryIndexAndRedirects(t *testing.T) {
	dir, files := compressDir(t)
	root := noListing{http.Dir(dir)}
	gz := http.Header{"Accept-Encoding": {"gzip"}}

	t.Run("index", func(t *testing.T) {
		r := serveReq(root, http.MethodGet, "/", gz)
		body, _ := io.ReadAll(r.Body)
		if r.StatusCode != http.StatusOK || r.Header.Get("Content-Encoding") != "gzip" {
			t.Fatalf("status %d, Content-Encoding %q", r.StatusCode, r.Header.Get("Content-Encoding"))
		}
		if !strings.HasPrefix(r.Header.Get("Content-Type"), "text/html") {
			t.Errorf("Content-Type %q", r.Header.Get("Content-Type"))
		}
		if !bytes.Equal(gunzip(t, body), files["index.html"]) {
			t.Error("body differs from index.html")
		}
	})
	t.Run("index.html redirects as before", func(t *testing.T) {
		r := serveReq(root, http.MethodGet, "/index.html", gz)
		if r.StatusCode != http.StatusMovedPermanently {
			t.Errorf("status %d, want 301", r.StatusCode)
		}
	})
	t.Run("missing file", func(t *testing.T) {
		r := serveReq(root, http.MethodGet, "/nope.json", gz)
		if r.StatusCode != http.StatusNotFound {
			t.Errorf("status %d, want 404", r.StatusCode)
		}
	})
}

func TestServeFileRangeAndConditionalRequests(t *testing.T) {
	dir, _ := compressDir(t)
	root := noListing{http.Dir(dir)}
	gzData, err := os.ReadFile(filepath.Join(dir, "data", "events.json.gz"))
	if err != nil {
		t.Fatal(err)
	}

	t.Run("range of the gzip version", func(t *testing.T) {
		r := serveReq(root, http.MethodGet, "/data/events.json", http.Header{"Accept-Encoding": {"gzip"}, "Range": {"bytes=0-9"}})
		body, _ := io.ReadAll(r.Body)
		if r.StatusCode != http.StatusPartialContent || r.Header.Get("Content-Encoding") != "gzip" {
			t.Fatalf("status %d, Content-Encoding %q; want 206, gzip", r.StatusCode, r.Header.Get("Content-Encoding"))
		}
		if !bytes.Equal(body, gzData[:10]) {
			t.Error("range is not the first bytes of the gzip file")
		}
	})
	t.Run("range of the identity version", func(t *testing.T) {
		r := serveReq(root, http.MethodGet, "/data/events.json", http.Header{"Range": {"bytes=0-9"}})
		body, _ := io.ReadAll(r.Body)
		if r.StatusCode != http.StatusPartialContent || string(body) != `{"events":` {
			t.Errorf("status %d, body %q", r.StatusCode, body)
		}
	})
	t.Run("unsatisfiable range drops the encoding", func(t *testing.T) {
		r := serveReq(root, http.MethodGet, "/data/events.json", http.Header{"Accept-Encoding": {"gzip"}, "Range": {"bytes=999999-"}})
		if r.StatusCode != http.StatusRequestedRangeNotSatisfiable || r.Header.Get("Content-Encoding") != "" {
			t.Errorf("status %d, Content-Encoding %q", r.StatusCode, r.Header.Get("Content-Encoding"))
		}
	})
	t.Run("not modified", func(t *testing.T) {
		since := time.Now().Add(time.Hour).UTC().Format(http.TimeFormat)
		r := serveReq(root, http.MethodGet, "/data/events.json", http.Header{"Accept-Encoding": {"gzip"}, "If-Modified-Since": {since}})
		if r.StatusCode != http.StatusNotModified {
			t.Errorf("status %d, want 304", r.StatusCode)
		}
	})
	t.Run("HEAD", func(t *testing.T) {
		r := serveReq(root, http.MethodHead, "/data/events.json", http.Header{"Accept-Encoding": {"gzip"}})
		if r.Header.Get("Content-Encoding") != "gzip" || r.Header.Get("Content-Length") != strconv.Itoa(len(gzData)) {
			t.Errorf("Content-Encoding %q, Content-Length %q; want gzip, %d", r.Header.Get("Content-Encoding"), r.Header.Get("Content-Length"), len(gzData))
		}
	})
}

func TestAcceptsGzip(t *testing.T) {
	for _, tc := range []struct {
		in   []string
		want bool
	}{
		{nil, false},
		{[]string{"gzip"}, true},
		{[]string{"GZIP"}, true},
		{[]string{"deflate, x-gzip"}, true},
		{[]string{"br", "gzip;q=0.5"}, true},
		{[]string{"gzip; q=0"}, false},
		{[]string{"gzip;q=0.000"}, false},
		{[]string{"*"}, true},
		{[]string{"*;q=0"}, false},
		{[]string{"gzip;q=0, *"}, false},
		{[]string{"identity"}, false},
		{[]string{"gzip;q=bogus"}, false},
	} {
		if got := acceptsGzip(tc.in); got != tc.want {
			t.Errorf("acceptsGzip(%q) = %v, want %v", tc.in, got, tc.want)
		}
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

func TestHandlerRejectsOtherMethods(t *testing.T) {
	inst, web := testInstance(t)
	s := &Server{Instance: inst, WebDir: web, PublicDir: inst.Path("public")}
	if err := s.Rebuild(); err != nil {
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
	if err := s.Rebuild(); err != nil {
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
