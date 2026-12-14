package app

import (
	"compress/gzip"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// Files of these types are compressed after a build, the same set nginx
// and most CDNs compress. Images and fonts are compressed already.
var compressibleExt = map[string]bool{
	".html": true, ".css": true, ".js": true, ".mjs": true, ".json": true,
	".webmanifest": true, ".ics": true, ".svg": true, ".xml": true, ".txt": true,
}

// compressMinSize: below this a response fits into a packet or two either
// way, and gzip's overhead eats most of the saving.
const compressMinSize = 1024

// precompress writes name.gz next to every compressible file of a build
// that gets at least 10% smaller. serve then sends it to clients that
// accept gzip (serveFile), so compression costs CPU once per build rather
// than once per request. A file it cannot compress is simply served as it
// is.
func precompress(dir string) error {
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !compressibleExt[filepath.Ext(p)] {
			return err
		}
		info, err := d.Info()
		if err != nil || info.Size() < compressMinSize {
			return err
		}
		return gzipFile(p, info)
	})
}

func gzipFile(p string, info fs.FileInfo) error {
	tmp, size, err := gzipToTemp(p)
	if err != nil {
		return err
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(tmp) // not worth keeping, or failed
		}
	}()
	if size > info.Size()*9/10 {
		return nil
	}
	if err := os.Chmod(tmp, 0o644); err != nil { //nolint:gosec // served like every other file of the build
		return err
	}
	// Same Last-Modified for both encodings, so conditional and range
	// requests behave alike whichever one a client got.
	if err := os.Chtimes(tmp, info.ModTime(), info.ModTime()); err != nil {
		return err
	}
	if err := os.Rename(tmp, p+".gz"); err != nil {
		return err
	}
	keep = true
	return nil
}

// gzipToTemp compresses p into a temporary file next to it and returns
// its name and size; on error, nothing is left behind.
func gzipToTemp(p string) (string, int64, error) {
	src, err := os.Open(p)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = src.Close() }() // opened read-only

	tmp, err := os.CreateTemp(filepath.Dir(p), ".gz-*")
	if err != nil {
		return "", 0, err
	}
	fail := func(err error) (string, int64, error) {
		_ = tmp.Close() // already failed; the file is removed
		_ = os.Remove(tmp.Name())
		return "", 0, err
	}
	zw, err := gzip.NewWriterLevel(tmp, gzip.DefaultCompression)
	if err != nil {
		return fail(err)
	}
	if _, err := io.Copy(zw, src); err != nil {
		return fail(err)
	}
	if err := zw.Close(); err != nil {
		return fail(err)
	}
	info, err := tmp.Stat()
	if err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		return fail(err)
	}
	return tmp.Name(), info.Size(), nil
}

// serveFile serves a file of the build, preferring its .gz version (see
// precompress) when the client accepts gzip. Everything else - directory
// index, redirects, 404 - is http.FileServer's job.
//
// Range and conditional requests are answered by http.ServeContent for the
// version sent, as RFC 9110 has it: a range of a gzip response is a range
// of the compressed bytes, and a client that resumes sends the same
// Accept-Encoding again.
func serveFile(w http.ResponseWriter, r *http.Request, root http.FileSystem) {
	name, ok := fileName(r.URL.Path)
	if ok {
		if gz, info := openGzip(root, name); gz != nil {
			defer func() { _ = gz.Close() }() // opened read-only
			// Both encodings exist, so caches must keep them apart, for
			// the identity response as much as for the gzip one.
			w.Header().Add("Vary", "Accept-Encoding")
			if acceptsGzip(r.Header.Values("Accept-Encoding")) {
				w.Header().Set("Content-Encoding", "gzip")
				if r.Header.Get("Range") == "" {
					// ServeContent leaves Content-Length out when
					// Content-Encoding is set.
					w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
				}
				// The name gives ServeContent the Content-Type of the
				// original, not application/gzip.
				http.ServeContent(w, r, name, info.ModTime(), gz)
				return
			}
		}
	}
	http.FileServer(root).ServeHTTP(w, r)
}

// fileName maps a request path to the file http.FileServer would send.
// Paths it answers with a redirect instead (".../index.html", unclean
// paths) report false.
func fileName(p string) (string, bool) {
	if !strings.HasPrefix(p, "/") || strings.HasSuffix(p, "/index.html") {
		return "", false
	}
	if strings.HasSuffix(p, "/") {
		p += "index.html"
	}
	if path.Clean(p) != p {
		return "", false
	}
	return p, true
}

// openGzip opens name.gz if both it and name are regular files.
func openGzip(root http.FileSystem, name string) (http.File, fs.FileInfo) {
	orig, err := root.Open(name)
	if err != nil {
		return nil, nil
	}
	oinfo, err := orig.Stat()
	_ = orig.Close() // only opened to check it exists
	if err != nil || oinfo.IsDir() {
		return nil, nil
	}
	gz, err := root.Open(name + ".gz")
	if err != nil {
		return nil, nil
	}
	info, err := gz.Stat()
	if err != nil || info.IsDir() {
		_ = gz.Close() // opened read-only
		return nil, nil
	}
	return gz, info
}

// acceptsGzip reads Accept-Encoding (RFC 9110, section 12.5.3): gzip, its
// alias x-gzip or "*", unless given a q-value of 0.
func acceptsGzip(values []string) bool {
	star := false
	for _, v := range values {
		for part := range strings.SplitSeq(v, ",") {
			coding, params, _ := strings.Cut(part, ";")
			coding = strings.ToLower(strings.TrimSpace(coding))
			ok := qNonZero(params)
			switch coding {
			case "gzip", "x-gzip":
				return ok
			case "*":
				star = ok
			}
		}
	}
	return star
}

// qNonZero reports whether the parameters of an Accept-Encoding entry
// leave it acceptable: no q, or a q above 0.
func qNonZero(params string) bool {
	for p := range strings.SplitSeq(params, ";") {
		k, v, _ := strings.Cut(p, "=")
		if strings.EqualFold(strings.TrimSpace(k), "q") {
			q, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
			return err == nil && q > 0
		}
	}
	return true
}
