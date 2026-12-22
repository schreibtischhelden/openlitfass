package site

import "strings"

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
// https are allowed then (ContentPolicyWithCustomScript); inline scripts
// stay blocked.
func ContentPolicy() string {
	return contentPolicy("'self'", "'self'")
}

// ContentPolicyWithCustomScript is ContentPolicy for a site with
// site/custom-script.js: scripts and connections over https are allowed.
func ContentPolicyWithCustomScript() string {
	return contentPolicy("'self' https:", "'self' https:")
}

func contentPolicy(script, connect string) string {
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
func (p page) CSP() string {
	if p.CustomScript {
		return ContentPolicyWithCustomScript()
	}
	return ContentPolicy()
}

// CSP is the policy for the meta tag in web/templates/layout.html.
func (p staticPage) CSP() string {
	if p.CustomScript {
		return ContentPolicyWithCustomScript()
	}
	return ContentPolicy()
}

// CSP is the policy for the meta tag in web/templates/embed.html, which
// never loads the instance script.
func (embedPage) CSP() string { return ContentPolicy() }
