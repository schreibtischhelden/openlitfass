package server

import (
	"net/http"
	"net/url"
	"strings"
)

// An instance can run under a path of a domain (baseUrl
// "https://musterstadt.example/calendar/"). The site's links are relative, so a reverse
// proxy that strips the path needs nothing from serve. One that keeps it sends
// "/calendar/…": serve takes the path of baseUrl off such requests. A path
// named like a directory of the site (such as "events") therefore needs a
// proxy that keeps it, see warnBasePath.

// basePath is the path of baseUrl with a slash at both ends, "/" without one.
func basePath(baseURL string) string {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return "/"
	}
	dir := strings.Trim(u.Path, "/")
	if dir == "" {
		return "/"
	}
	return "/" + dir + "/"
}

// underBasePath serves next both at the root and below base. "/calendar"
// leads to "/calendar/".
func underBasePath(base string, next http.Handler) http.Handler {
	if base == "/" {
		return next
	}
	dir := strings.TrimSuffix(base, "/")
	stripped := http.StripPrefix(dir, next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == dir:
			// Relative, as a proxy may serve this below a further path.
			u := url.URL{Path: dir[strings.LastIndex(dir, "/")+1:] + "/", RawQuery: r.URL.RawQuery}
			w.Header().Set("Location", u.String())
			w.WriteHeader(http.StatusMovedPermanently)
		case strings.HasPrefix(r.URL.Path, base):
			stripped.ServeHTTP(w, r)
		default:
			next.ServeHTTP(w, r)
		}
	})
}
