package sources

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// A source is configured for one host. What that host answers must not
// send the instance to another one: a publisher (or whoever controls its
// feed) could otherwise make every run request any third host with the
// openLitfass User-Agent, and that host's answer would be read as the
// source's content. A redirect, a json nextPath and a link collected by a
// step are therefore only requested on the host they came from.

// maxRedirects is how many redirects a source request follows (the default
// of net/http, which a CheckRedirect of our own replaces).
const maxRedirects = 10

// OffHostError means a follow-up request was not made because it would
// have left the host of the request it came from. It is an ordinary
// failure of the source, not a publisher's opt-out.
type OffHostError struct {
	Kind   string // "redirect", "next page" or "collected link"
	From   string // the request that named Target
	Target string // the request that was not made
	Reason string
}

func (e *OffHostError) Error() string {
	return fmt.Sprintf("%s from %s to %s is not followed: %s; if the source has moved, correct its URL",
		e.Kind, e.From, e.Target, e.Reason)
}

// checkFollowUp returns an *OffHostError unless target may be requested as
// a follow-up of a request to origin, prev being the request that named
// target. The host name must be origin's or differ from it only by a
// leading "www." (either way; the port is not compared), and the scheme
// may change from http to https but never back.
func checkFollowUp(kind string, origin, prev, target *url.URL) error {
	var reason string
	switch {
	case prev.Scheme == "https" && target.Scheme != "https":
		reason = "it leads from https to " + target.Scheme
	case !sameSite(origin.Hostname(), target.Hostname()):
		reason = fmt.Sprintf("%q is another host than %q", target.Hostname(), origin.Hostname())
	default:
		return nil
	}
	return &OffHostError{Kind: kind, From: prev.Redacted(), Target: target.Redacted(), Reason: reason}
}

// checkFollowUpURL is checkFollowUp for URLs as strings. A URL that cannot
// be parsed or names no host passes: the request itself then fails with
// the better message.
func checkFollowUpURL(kind, origin, prev, target string) error {
	o, errO := url.Parse(origin)
	p, errP := url.Parse(prev)
	t, errT := url.Parse(target)
	if errO != nil || errP != nil || errT != nil || o.Hostname() == "" || t.Hostname() == "" {
		return nil
	}
	return checkFollowUp(kind, o, p, t)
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

// checkRedirect is the CheckRedirect of httpClient: at most maxRedirects
// hops, none of them off the host of the first request.
func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= maxRedirects {
		return fmt.Errorf("stopped after %d redirects", maxRedirects)
	}
	return checkFollowUp("redirect", via[0].URL, via[len(via)-1].URL, req.URL)
}
