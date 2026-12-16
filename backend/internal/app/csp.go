package app

import (
	"net/http"
	"strings"
)

// ContentPolicy is the Content-Security-Policy of the built site. The
// pages carry it as a meta tag, because hosting such as GitHub Pages
// cannot set headers; serve also sends it as a header (securityHeaders).
//
// Scripts come only from the site itself: the pages have no inline
// scripts and no event handler attributes, so an escape missed in feed
// data cannot run code. Inline styles stay allowed: the app positions
// elements with style attributes, and instance logos (inlined SVG) often
// carry style attributes or a <style> element.
//
// Event images and map tiles are loaded over https from wherever the
// source points. An instance with site/custom-script.js usually loads a
// statistics tool from its own host, so scripts and connections over
// https are allowed then; inline scripts stay blocked.
func ContentPolicy(customScript bool) string {
	script, connect := "'self'", "'self'"
	if customScript {
		script, connect = "'self' https:", "'self' https:"
	}
	return strings.Join([]string{
		"default-src 'self'",
		"script-src " + script,
		"style-src 'self' 'unsafe-inline'",
		"img-src 'self' data: https:",
		"connect-src " + connect,
		"object-src 'none'",
		"base-uri 'self'",
		"form-action 'self'",
	}, "; ")
}

// CSP is the policy for the meta tag in web/index.html.
func (p page) CSP() string { return ContentPolicy(p.CustomScript) }

// CSP is the policy for the meta tag in web/templates/layout.html.
func (p staticPage) CSP() string { return ContentPolicy(p.CustomScript) }

// CSP is the policy for the meta tag in web/templates/embed.html, which
// never loads the instance script.
func (embedPage) CSP() string { return ContentPolicy(false) }

// permissionsPolicy is sent with every file of the site except embed.html.
const permissionsPolicy = "camera=(), microphone=(), geolocation=(self), payment=(), usb=()"

// embedPermissionsPolicy is sent with embed.html, which other websites show
// in iframes: no browser feature is allowed there.
const embedPermissionsPolicy = "camera=(), microphone=(), geolocation=(), payment=(), usb=()"

// securityHeaders sets the headers serve adds to every file of the site.
// frame-ancestors and X-Frame-Options only work as headers; with other
// hosting the operator sets them (see the docs). embed.html is made to be
// shown in iframes on any website (see embed.go), every other page only in
// frames of the site itself.
//
// The app may ask for the location for its "In der Nähe" filter, so
// geolocation is allowed for the site itself; the distances are calculated
// in the browser and the position is never sent. embed.html offers no such
// filter and runs inside other websites, so it keeps geolocation blocked.
func securityHeaders(w http.ResponseWriter, p, policy string) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
	if p == "/"+EmbedFile {
		h.Set("Permissions-Policy", embedPermissionsPolicy)
		h.Set("Content-Security-Policy", policy+"; frame-ancestors *")
		return
	}
	h.Set("Permissions-Policy", permissionsPolicy)
	h.Set("Content-Security-Policy", policy+"; frame-ancestors 'self'")
	h.Set("X-Frame-Options", "SAMEORIGIN")
}
