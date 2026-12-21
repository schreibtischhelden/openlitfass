package httpfetch

import (
	"strings"
	"sync/atomic"
)

// productToken is the name openLitfass sends in its User-Agent and looks
// for in robots.txt groups (RFC 9309 matches it case-insensitively).
const productToken = "openLitfass"

// projectURL tells site operators where to find out who is fetching.
const projectURL = "https://openlitfass.org"

var currentUserAgent atomic.Pointer[string]

// SetUserAgent sets the User-Agent of every source request:
// "openLitfass/<version> (+https://openlitfass.org; +<contact>)". contact
// is the instance's own URL (instance.json userAgentContact, else baseUrl)
// and is left out when empty.
func SetUserAgent(version, contact string) {
	ua := buildUserAgent(version, contact)
	currentUserAgent.Store(&ua)
}

// UserAgent is the User-Agent header sources send.
func UserAgent() string {
	if ua := currentUserAgent.Load(); ua != nil {
		return *ua
	}
	return buildUserAgent("", "")
}

// ProjectUserAgent is the User-Agent without the instance part, for
// requests to the openLitfass project itself (update check): the project
// has no need to learn which instance is asking.
func ProjectUserAgent(version string) string {
	return buildUserAgent(version, "")
}

func buildUserAgent(version, contact string) string {
	version = strings.TrimPrefix(strings.TrimSpace(version), "v")
	if version == "" {
		version = "dev"
	}
	comment := "+" + projectURL
	if c := sanitizeComment(contact); c != "" {
		comment += "; +" + c
	}
	return productToken + "/" + version + " (" + comment + ")"
}

// sanitizeComment keeps contact usable inside the header's comment: no
// control characters, no parentheses or separators that would end it.
func sanitizeComment(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if isControl(r) || r == '(' || r == ')' || r == ';' {
			return -1
		}
		return r
	}, s))
}
