package httpfetch

import (
	"net/url"
	"strings"
)

func effectivePort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if u.Scheme == "http" {
		return "80"
	}
	return "443"
}

func hostPort(host, port string) string {
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if port == "443" {
		return host
	}
	return host + ":" + port
}

// sameSite reports whether two host names are equal or differ only by a
// leading "www.".
func sameSite(a, b string) bool {
	a, b = CanonicalHost(a), CanonicalHost(b)
	return a == b || a == "www."+b || b == "www."+a
}

// CanonicalHost is h in lower case without the trailing dot of a fully
// qualified name.
func CanonicalHost(h string) string {
	return strings.TrimSuffix(strings.ToLower(h), ".")
}
