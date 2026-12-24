package server

import (
	"net/http"
	"net/url"
	"strings"

	"openlitfass/backend/internal/site"
)

// redirectTarget is where the request path p leads by one of the rewrites, as a
// reference relative to p: a proxy may serve the site below a path of its own,
// which an absolute one would lose. ok is false when none applies.
func redirectTarget(rewrites []site.Rewrite, p string) (string, bool) {
	for _, rw := range rewrites {
		rest, ok := strings.CutPrefix(p, "/"+rw.From)
		switch {
		case p+"/" == "/"+rw.From:
			rest = ""
		case !ok:
			continue
		}
		up := strings.Repeat("../", strings.Count(strings.TrimPrefix(p, "/"), "/"))
		to := up + rw.To + rest
		if to == "" {
			to = "./"
		}
		return to, true
	}
	return "", false
}

// redirect answers a request for an address that only leads to another one with
// 301, keeping the query. It reports whether it did.
func redirect(w http.ResponseWriter, r *http.Request, rewrites []site.Rewrite) bool {
	to, ok := redirectTarget(rewrites, r.URL.Path)
	if !ok {
		return false
	}
	u := url.URL{Path: to, RawQuery: r.URL.RawQuery}
	// Set by hand: http.Redirect would make the reference absolute.
	w.Header().Set("Location", u.String())
	w.WriteHeader(http.StatusMovedPermanently)
	return true
}
