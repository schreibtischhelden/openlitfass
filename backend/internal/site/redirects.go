package site

import (
	"cmp"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// Pages that only lead on. Static hosting such as GitHub Pages cannot send a
// 301; serve does (server/redirect.go). js/redirect.js keeps the query and the
// part after "#"; without JavaScript the meta refresh leads to the page.
var redirectPage = template.Must(template.New("redirect").Parse(`<!DOCTYPE html>
<html lang="{{.Lang}}">
<head>
<meta charset="UTF-8">
<title>{{.Title}}</title>
{{if .Canonical}}<link rel="canonical" href="{{.Canonical}}">
{{end}}<script src="{{.Script}}" data-to="{{.To}}"></script>
<noscript><meta http-equiv="refresh" content="0; url={{.To}}"></noscript>
</head>
<body>
<p><a href="{{.To}}">{{.Title}}</a></p>
</body>
</html>
`))

// writeRedirects writes a redirect page for every page below the To of each
// rewrite. A file that exists is left alone.
func (b *builder) writeRedirects(rewrites []Rewrite) error {
	r := b.renderer()
	for _, rw := range rewrites {
		pages, err := pagesAt(b.out, rw.To)
		if err != nil {
			return err
		}
		for _, page := range pages {
			from := rw.From + strings.TrimPrefix(page, rw.To)
			if err := b.writeRedirect(r, from, page); err != nil {
				return fmt.Errorf("%s: %w", from, err)
			}
		}
	}
	return nil
}

// writeRedirect writes the page at from that leads to page, both files
// relative to the site root.
func (b *builder) writeRedirect(r pageRenderer, from, page string) error {
	file := filepath.Join(b.out, filepath.FromSlash(from))
	if fileExists(file) {
		return nil
	}
	// "/" would choose the language of the visitor: the folder of the default
	// language is a start page of that language.
	if page == "index.html" {
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return err
		}
		return b.startPageAt(from, b.langs[:1])
	}
	target := strings.TrimSuffix(page, "index.html")
	assets := strings.Repeat("../", strings.Count(from, "/"))
	canonical := ""
	if b.siteURL() != "" {
		canonical = b.siteURL() + "/" + target
	}
	lang := b.langs[0]
	for _, l := range b.langs[1:] {
		if strings.HasPrefix(target, l.Prefix) {
			lang = l
		}
	}
	data := struct{ Lang, Title, Canonical, Script, To string }{
		lang.Tag, b.inst.Config.Name, canonical, assets + b.asset(redirectScript), cmp.Or(assets+target, "./")}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return r.render(redirectPage, "redirect", data, file)
}

// pagesAt lists the pages below a directory of the site ("en/events/", with
// its months, without days and weeks); none when it does not exist. For the root ("") these are the
// pages of the default language.
func pagesAt(out, target string) ([]string, error) {
	if target == "" {
		return rootPages(out)
	}
	entries, err := os.ReadDir(filepath.Join(out, filepath.FromSlash(target)))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var pages []string
	for _, e := range entries {
		name := target + e.Name()
		switch {
		case !e.IsDir() && path.Ext(name) == ".html":
			pages = append(pages, name)
		// Only the months: days and weeks never were at a former address.
		case e.IsDir() && isMonth(e.Name()) && fileExists(filepath.Join(out, filepath.FromSlash(name), "index.html")):
			pages = append(pages, name+"/index.html")
		}
	}
	return pages, nil
}

// isMonth reports whether name is the directory of a month page.
func isMonth(name string) bool {
	_, err := time.Parse("2006-01", name)
	return err == nil
}

func rootPages(out string) ([]string, error) {
	pages := []string{"index.html"}
	if fileExists(filepath.Join(out, EmbedFile)) {
		pages = append(pages, EmbedFile)
	}
	for _, view := range views {
		found, err := pagesAt(out, view+"/")
		if err != nil {
			return nil, err
		}
		pages = append(pages, found...)
	}
	return pages, nil
}

// startPage is what "/" and "/<language>/" show for a moment. js/start.js
// leads on to the events, or to the view that a former address meant; without
// JavaScript the meta refresh does. Link previews do not follow either, so the
// page has what they show.
var startPage = template.Must(template.New("start").Parse(`<!DOCTYPE html>
<html lang="{{.Lang}}">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<title>{{.Title}}</title>
{{with .Description}}<meta name="description" content="{{.}}">
<meta property="og:description" content="{{.}}">
{{end}}<meta property="og:type" content="website">
<meta property="og:site_name" content="{{.Name}}">
<meta property="og:title" content="{{.Title}}">
{{with .Canonical}}<link rel="canonical" href="{{.}}">
<meta property="og:url" content="{{.}}">
{{end}}<link rel="icon" href="{{.Root}}favicon.svg" type="image/svg+xml">
<script src="{{.Script}}" data-versions="{{.Versions}}"></script>
<noscript><meta http-equiv="refresh" content="0; url={{(index .Links 0).URL}}"></noscript>
</head>
<body>
{{range .Links}}<p><a href="{{.URL}}" hreflang="{{.Lang}}" lang="{{.Lang}}">{{$.Title}} – {{.Name}}</a></p>
{{end}}</body>
</html>
`))

// startPages writes "/", which leads to the language of the visitor, and
// "/<language>/" for each further language.
func (b *builder) startPages() error {
	if err := b.startPageAt("index.html", b.langs); err != nil {
		return err
	}
	for _, l := range b.langs[1:] {
		if err := b.startPageAt(l.Prefix+"index.html", []siteLanguage{l}); err != nil {
			return err
		}
	}
	return nil
}

// startPageAt writes a page that leads to one of langs, the first by default.
func (b *builder) startPageAt(file string, langs []siteLanguage) error {
	def := langs[0]
	c := b.inst.Config.In(def.Tag)
	root := strings.Repeat("../", strings.Count(file, "/"))
	versions := make([]string, 0, len(langs))
	links := make([]version, 0, len(langs))
	for _, l := range langs {
		versions = append(versions, l.Code+"="+root+l.Prefix)
		links = append(links, version{Lang: l.Code, Name: l.Name, URL: root + l.Prefix + eventsDir + "/"})
	}
	data := struct {
		Lang, Name, Title, Description, Canonical, Root, Script, Versions string
		Links                                                             []version
	}{
		Lang: def.Tag, Name: c.Name, Title: cmp.Or(c.Title, c.Name), Description: c.Description,
		Canonical: b.in(def).abs(eventsDir + "/"), Root: root, Script: root + b.asset(startScript), Versions: strings.Join(versions, " "), Links: links,
	}
	r := b.renderer()
	if err := r.render(startPage, "start", data, filepath.Join(b.out, filepath.FromSlash(file))); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	return nil
}
