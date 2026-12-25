package server

import (
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"
)

// serveFile serves a file of the build, preferring its .gz version (see
// precompress) when the client accepts gzip. An unknown address gets the
// error page (serveMissing). Everything else - directory index, redirects -
// is http.FileServer's job.
//
// Range and conditional requests are answered by http.ServeContent for the
// version sent, as RFC 9110 has it: a range of a gzip response is a range
// of the compressed bytes, and a client that resumes sends the same
// Accept-Encoding again.
//
//nolint:nestif // accepted: over the size or complexity limit, split when next changed
//revive:disable:max-control-nesting accepted: nested too deeply, reduced when next changed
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
	if serveMissing(w, r, root) {
		return
	}
	http.FileServer(root).ServeHTTP(w, r)
}

//revive:enable:max-control-nesting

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
