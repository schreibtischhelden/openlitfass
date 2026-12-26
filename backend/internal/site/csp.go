package site

import (
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"openlitfass/backend/internal/instance"
)

// ContentPolicy is the Content-Security-Policy of the built site. The
// pages carry it as a meta tag, because hosting such as GitHub Pages
// cannot set headers; serve also sends it as a header (securityHeaders).
//
// Scripts and styles come only from the site itself: the pages have no
// inline scripts, no event handler attributes and no inline styles, so an
// escape missed in feed data can neither run code nor restyle the page.
// Values set from scripts (element.style) are not affected. An inlined
// instance logo with styles of its own needs inline styles; they are
// allowed then (hasInlineStyle).
//
// Event images and map tiles are loaded over https from wherever the
// source points. An instance with site/custom-script.js usually loads a
// statistics tool from its own host, so scripts and connections over
// https are allowed then, and inline styles, because such tools often add
// a <style> element (ContentPolicyWithCustomScript); inline scripts stay
// blocked.
func ContentPolicy() string {
	return contentPolicy(false, false)
}

// ContentPolicyWithCustomScript is ContentPolicy for a site with
// site/custom-script.js: scripts and connections over https are allowed,
// and inline styles.
func ContentPolicyWithCustomScript() string {
	return contentPolicy(true, true)
}

func contentPolicy(customScript, inlineStyles bool) string {
	external, style := "", ""
	if customScript {
		external = " https:"
	}
	if inlineStyles {
		style = " 'unsafe-inline'"
	}
	return strings.Join([]string{
		"default-src 'self'",
		"script-src 'self'" + external,
		"style-src 'self'" + style,
		"img-src 'self' data: https:",
		"connect-src 'self'" + external,
		"object-src 'none'",
		"base-uri 'self'",
		"form-action 'self'",
	}, "; ")
}

var inlineStyle = regexp.MustCompile(`(?i)<style\b|\sstyle\s*=`)

func hasInlineStyle(logo template.HTML) bool { return inlineStyle.MatchString(string(logo)) }

// pagePolicy is the policy of a page with the instance logo.
func pagePolicy(customScript bool, logo template.HTML) string {
	return contentPolicy(customScript, customScript || hasInlineStyle(logo))
}

// CSP is the policy for the meta tag in web/index.html.
func (p *page) CSP() string { return pagePolicy(p.CustomScript, p.Logo) }

// CSP is the policy for the meta tag in web/templates/layout.html.
func (p *staticPage) CSP() string { return pagePolicy(p.CustomScript, p.Logo) }

// CSP is the policy for the meta tag in web/templates/embed.html, which
// has no logo and never loads the instance script.
func (embedPage) CSP() string { return ContentPolicy() }

// Policies are the policies serve sends for a build. The zero value is the
// strict ContentPolicy for every path.
type Policies struct {
	site     string
	own      string
	ownPages map[string]bool // HTML files from <instance>/site/, as URL paths
}

// For returns the policy for a URL path. The HTML pages an instance brings
// itself (legal notice, privacy policy) may use inline styles: existing
// ones do, and they contain no data from feeds.
func (p Policies) For(urlPath string) string {
	file := path.Clean("/" + urlPath)
	if strings.HasSuffix(urlPath, "/") {
		file = path.Join(file, "index.html")
	}
	switch {
	case p.ownPages[file]:
		return p.own
	case p.site != "":
		return p.site
	}
	return ContentPolicy()
}

// PoliciesOf returns the policies for the site Build wrote to out.
func PoliciesOf(inst instance.Instance, webDir, out string) (Policies, error) {
	logo, err := readLogo(webDir, inst)
	if err != nil {
		return Policies{}, err
	}
	script := fileExists(filepath.Join(out, CustomScriptFile))
	p := Policies{site: pagePolicy(script, logo), own: contentPolicy(script, true), ownPages: map[string]bool{}}
	err = filepath.WalkDir(inst.SiteDir(), func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(file) != ".html" {
			return err
		}
		rel, err := filepath.Rel(inst.SiteDir(), file)
		p.ownPages["/"+filepath.ToSlash(rel)] = true
		return err
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Policies{}, fmt.Errorf("list instance pages: %w", err)
	}
	return p, nil
}
