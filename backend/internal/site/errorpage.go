package site

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strings"

	"openlitfass/backend/internal/places"
	"openlitfass/backend/internal/settings"
)

// ErrorFile is the page for unknown addresses, one per interface language.
// GitHub Pages sends the one in the root; serve sends that of the language of
// the address, both with status 404.
const ErrorFile = "404.html"

// errorInfo is what only the error page has.
type errorInfo struct {
	StaticPages bool // the static list of events exists
	Places      bool // the instance has places
	// Languages are the prefixes that js/error-language.js looks for, "en fr";
	// only on the page in the root, "" else.
	Languages string
}

// errorPage writes the error page in the language of b. A file that the
// instance brings itself (site/404.html) stays.
func (b *builder) errorPage(opts settings.SiteOptions) error {
	dst := filepath.Join(b.dir(), ErrorFile)
	if fileExists(dst) {
		return nil
	}
	tmpl, err := b.template(ErrorFile, "layout.html")
	if err != nil || tmpl == nil {
		return err
	}
	links := b.links(func(Dirs) string { return ErrorFile })
	// The page answers addresses at any depth, so nothing on it may be relative.
	root := b.rootPath()
	for i, m := range links.Menu {
		links.Menu[i].URL = root + strings.TrimPrefix(m.URL, links.Assets)
	}
	links.Assets = root
	// It stands for no address of its own, and the language is that of the
	// address asked for.
	links.Alternates, links.OGLocales, links.Detect = nil, nil, ""

	p := b.staticPage(links)
	p.Root = root + b.lang.Prefix
	p.PageTitle = b.texts.T("missing.page") + " – " + p.Name
	p.Error = &errorInfo{StaticPages: opts.StaticPages, Places: fileExists(filepath.Join(b.inst.Dir, places.FileName))}
	if b.lang.Prefix == "" {
		var codes []string
		for _, l := range b.langs[1:] {
			codes = append(codes, l.Code)
		}
		p.Error.Languages = strings.Join(codes, " ")
	}
	if err := (&pageRenderer{}).render(tmpl, ErrorFile, p, dst); err != nil {
		return fmt.Errorf("%s: %w", ErrorFile, err)
	}
	return nil
}

// rootPath is the path of the site on its host, "/" or that of baseUrl
// ("/kiez/"), always with a slash at both ends.
func (b *builder) rootPath() string {
	u, err := url.Parse(b.siteURL())
	if err != nil {
		return "/"
	}
	dir := strings.Trim(u.EscapedPath(), "/")
	if dir == "" {
		return "/"
	}
	return "/" + dir + "/"
}
