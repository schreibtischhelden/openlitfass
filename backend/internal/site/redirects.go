package site

import (
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Redirect pages for static hosting such as GitHub Pages, which cannot send a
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

// writeRedirects writes a redirect page for every page of the default
// language below the From of each rewrite. A file that exists is left alone.
func (b *builder) writeRedirects(rewrites []Rewrite) error {
	r := b.renderer()
	for _, rw := range rewrites {
		pages, err := defaultPages(b.out, rw, b.langs[0].Dirs)
		if err != nil {
			return err
		}
		for _, page := range pages {
			from := rw.From + strings.TrimPrefix(page, rw.To)
			file := filepath.Join(b.out, filepath.FromSlash(from))
			if fileExists(file) {
				continue
			}
			target := strings.TrimSuffix(page, "index.html")
			assets := strings.Repeat("../", strings.Count(from, "/"))
			to := assets + target
			if to == "" {
				to = "./"
			}
			data := struct{ Lang, Title, Canonical, Script, To string }{
				b.inst.Config.Language, b.inst.Config.Name, b.abs(target), assets + b.asset(redirectScript), to}
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
				return err
			}
			if err := r.render(redirectPage, "redirect", data, file); err != nil {
				return fmt.Errorf("%s: %w", from, err)
			}
		}
	}
	return nil
}

// defaultPages lists the pages of the default language that rw leads to, as
// paths relative to the site root: with To "" all of them, else those below To.
func defaultPages(out string, rw Rewrite, dirs Dirs) ([]string, error) {
	var pages, roots []string
	if rw.To == "" {
		for _, name := range []string{"index.html", EmbedFile} {
			if fileExists(filepath.Join(out, name)) {
				pages = append(pages, name)
			}
		}
		roots = []string{dirs.Events, dirs.Places}
	} else {
		roots = []string{strings.TrimSuffix(rw.To, "/")}
	}
	for _, root := range roots {
		entries, err := os.ReadDir(filepath.Join(out, root))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			name := root + "/" + e.Name()
			switch {
			case !e.IsDir() && path.Ext(name) == ".html":
				pages = append(pages, name)
			case e.IsDir() && fileExists(filepath.Join(out, filepath.FromSlash(name), "index.html")): // a month
				pages = append(pages, name+"/index.html")
			}
		}
	}
	return pages, nil
}
