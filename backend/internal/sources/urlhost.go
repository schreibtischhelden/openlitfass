package sources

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
	a, b = canonicalHost(a), canonicalHost(b)
	return a == b || a == "www."+b || b == "www."+a
}

func canonicalHost(h string) string {
	return strings.TrimSuffix(strings.ToLower(h), ".")
}
