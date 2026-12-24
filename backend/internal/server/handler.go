package server

import (
	"errors"
	"io/fs"
	"mime"
	"net/http"
	"slices"
	"strings"
	"syscall"

	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/site"
)

// Types Go's built-in table lacks. Responses carry nosniff, so browsers
// need the right type.
func init() {
	_ = mime.AddExtensionType(".webmanifest", "application/manifest+json")
	_ = mime.AddExtensionType(".ics", "text/calendar; charset=utf-8")
}

// maxPathLen is far above any path of a build; longer ones are probes.
const maxPathLen = 2048

// checkRequest answers what the site never serves before it reaches the
// file system: methods other than GET and HEAD (405) and over-long paths
// (414; the file system would fail with "file name too long", which
// http.FileServer turns into 500).
func checkRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}
		if len(r.URL.Path) > maxPathLen {
			http.Error(w, http.StatusText(http.StatusRequestURITooLong), http.StatusRequestURITooLong)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// setCacheHeaders: data, the page itself, the manifest and the service
// worker must always be revalidated (they change with every build); other
// assets may be cached briefly. The service worker handles offline use.
func setCacheHeaders(w http.ResponseWriter, p string) {
	switch {
	case p == "/" || languageStart(p) || strings.HasSuffix(p, ".html") || strings.HasPrefix(p, "/data/") ||
		p == "/sw.js" || strings.HasSuffix(p, "/manifest.webmanifest"):
		w.Header().Set("Cache-Control", "no-cache")
	default:
		w.Header().Set("Cache-Control", "public, max-age=3600")
	}
}

// languageStart reports whether p is the start page of a further language
// ("/en/").
func languageStart(p string) bool {
	return slices.ContainsFunc(instance.InterfaceLanguages(), func(l string) bool { return p == "/"+l+"/" })
}

// isEmbed reports whether p is the embed page of a language.
func isEmbed(p string) bool {
	if p == "/"+site.EmbedFile {
		return true
	}
	return slices.ContainsFunc(instance.InterfaceLanguages(), func(l string) bool { return p == "/"+l+"/"+site.EmbedFile })
}

// noListing hides directory listings (e.g. /data/) and the build marker.
type noListing struct{ fs http.FileSystem }

func (n noListing) Open(name string) (http.File, error) {
	if strings.HasSuffix(name, "/"+site.BuildMarker) {
		return nil, fs.ErrNotExist
	}
	f, err := n.fs.Open(name)
	if errors.Is(err, syscall.ENAMETOOLONG) {
		// A path segment longer than the file system allows, within
		// maxPathLen: no such file, not a server error.
		return nil, fs.ErrNotExist
	}
	if err != nil {
		return nil, err
	}
	if st, err := f.Stat(); err == nil && st.IsDir() {
		idx, err := n.fs.Open(strings.TrimSuffix(name, "/") + "/index.html")
		if err != nil {
			_ = f.Close() // opened read-only; nothing to flush
			return nil, fs.ErrNotExist
		}
		_ = idx.Close() // only opened to check it exists
	}
	return f, nil
}
