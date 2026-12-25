package site

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strings"

	"openlitfass/backend/internal/settings"
)

// ErrorFile is the page for unknown addresses, one per interface language.
// GitHub Pages sends the one in the root; serve sends that of the language of
// the address, both with status 404.
const ErrorFile = "404.html"

// errorInfo is what only the error page has.
type errorInfo struct {
	StaticPages bool // the static list of events exists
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
	p := b.staticPage(func(Dirs) string { return ErrorFile })
	// The page answers addresses at any depth, so nothing on it may be relative.
	root := b.rootPath()
	for i, m := range p.Menu {
		p.Menu[i].URL = root + strings.TrimPrefix(m.URL, p.Assets)
	}
	p.Assets, p.Root = root, root+b.lang.Prefix
	p.Imprint, p.Privacy = relToRoot(root, p.ImprintURL), relToRoot(root, p.PrivacyURL)
	// It stands for no address of its own, and the language is that of the
	// address asked for.
	p.Canonical, p.Alternates, p.OGLocales, p.Detect = "", nil, nil, ""

	p.PageTitle = b.texts.T("missing.page") + " – " + p.Name
	p.Error = &errorInfo{StaticPages: opts.StaticPages}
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
