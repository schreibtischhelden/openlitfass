package server

import (
	"errors"
	"io"
	"io/fs"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"

	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/site"
)

// serveMissing answers a request for a file that does not exist with the
// error page of the build and status 404, the file that static hosting sends
// as well. It reports false when the file exists, when the build has no error
// page, and for a request from a script or an image, which has no use for one.
func serveMissing(w http.ResponseWriter, r *http.Request, root http.FileSystem) bool {
	// http.FileServer redirects these before it looks for the file.
	if strings.HasSuffix(r.URL.Path, "/index.html") || !isMissing(root, path.Clean("/"+r.URL.Path)) {
		return false
	}
	// The answer depends on it, whether or not it is the page.
	w.Header().Add("Vary", "Accept")
	if !wantsPage(r) {
		return false
	}
	name := errorFile(r.URL.Path)
	if isMissing(root, name) {
		name = "/" + site.ErrorFile
	}
	page, size, isGzip := openErrorPage(root, name, acceptsGzip(r.Header.Values("Accept-Encoding")))
	if page == nil {
		return false
	}
	defer func() { _ = page.Close() }() // opened read-only
	h := w.Header()
	h.Add("Vary", "Accept-Encoding")
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Length", strconv.FormatInt(size, 10))
	// The page may exist after the next build.
	h.Set("Cache-Control", "no-cache")
	if isGzip {
		h.Set("Content-Encoding", "gzip")
	}
	w.WriteHeader(http.StatusNotFound)
	if r.Method != http.MethodHead {
		_, _ = io.Copy(w, page) // the client may be gone
	}
	return true
}

func isMissing(root http.FileSystem, name string) bool {
	f, err := root.Open(name)
	if err != nil {
		return errors.Is(err, fs.ErrNotExist)
	}
	_ = f.Close() // only opened to check it exists
	return false
}

// wantsPage tells a visitor from a script or an image: browsers name text/html
// when they open an address. Clients that take anything, such as curl, get the
// page for addresses that look like one.
func wantsPage(r *http.Request) bool {
	if strings.Contains(strings.Join(r.Header.Values("Accept"), ","), "text/html") {
		return true
	}
	ext := path.Ext(r.URL.Path)
	return (ext == "" || ext == ".html") && r.Header.Get("Sec-Fetch-Dest") == ""
}

// errorFile is the error page in the language of the address.
func errorFile(p string) string {
	code, _, isBelow := strings.Cut(strings.TrimPrefix(p, "/"), "/")
	if isBelow && slices.Contains(instance.InterfaceLanguages(), code) {
		return "/" + code + "/" + site.ErrorFile
	}
	return "/" + site.ErrorFile
}

// openErrorPage opens the error page or its .gz version, nil without one.
func openErrorPage(root http.FileSystem, name string, canGzip bool) (page http.File, size int64, isGzip bool) {
	if canGzip {
		if gz, info := openGzip(root, name); gz != nil {
			return gz, info.Size(), true
		}
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, 0, false
	}
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		_ = f.Close() // opened read-only
		return nil, 0, false
	}
	return f, info.Size(), false
}
