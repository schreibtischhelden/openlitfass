package site

import (
	"context"
	"errors"
	"html/template"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"openlitfass/backend/internal/i18n"
	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/langtag"
	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/places"
)

// builder is what every step of a Build needs.
type builder struct {
	// ctx cancels the Build that the builder belongs to and lives no longer.
	ctx    context.Context
	inst   instance.Instance
	webDir string
	out    string
	clk    model.Clock     // "today" and the zone of the pages
	texts  *i18n.Catalogue // in the language of lang
	logo   template.HTML
	l      *slog.Logger
	langs  []siteLanguage // every language of the site, the default first
	lang   siteLanguage   // the one this builder writes
	// feedsPrefix is the directory above the feeds the pages link: that of a
	// further language, "" for the default one.
	feedsPrefix string
	// content is the language of the texts of the instance and of the events
	// that name none.
	content string
	// commands are the words of the search field, the same on every page.
	commands []commandWords
	// darkTiles is the address of the map tiles for dark mode (map.go).
	darkTiles string
	// bundled says that the pages load the bundles (bundle.go).
	bundled bool
	// assets are the hashed names of the files the pages load (assets.go).
	assets map[string]string
}

// in returns a builder that writes the pages of another language.
func (b *builder) in(lang siteLanguage) *builder {
	c := *b
	c.lang, c.texts, c.inst.Config.Language = lang, lang.texts, lang.Tag
	return &c
}

// renderer renders the many pages of a step; it stops with the build.
func (b *builder) renderer() pageRenderer { return pageRenderer{ctx: b.ctx} }

// dir is where the pages of the language of b go.
func (b *builder) dir() string { return filepath.Join(b.out, filepath.FromSlash(b.lang.Prefix)) }

// template parses files of <webDir>/templates/ with the functions for the
// texts; the first is the page. nil without an error when that one does not
// exist (an older or customised web dir): the page is skipped.
func (b *builder) template(files ...string) (*template.Template, error) {
	paths := make([]string, len(files))
	for i, f := range files {
		paths[i] = filepath.Join(b.webDir, templatesDir, f)
	}
	if _, err := os.Stat(paths[0]); errors.Is(err, fs.ErrNotExist) {
		b.l.Warn("no template, page skipped", slog.String("file", paths[0]))
		return nil, nil
	}
	return b.parse(paths...)
}

// partsFile holds the templates that the pages share.
const partsFile = "parts.html"

func (b *builder) parse(paths ...string) (*template.Template, error) {
	// Missing in an older or customised web dir, whose pages do not use it.
	if parts := filepath.Join(b.webDir, templatesDir, partsFile); fileExists(parts) {
		paths = append(paths, parts)
	}
	return template.New(filepath.Base(paths[0])).Funcs(b.texts.Funcs()).Funcs(b.contentFuncs()).
		Funcs(template.FuncMap{"numericDate": b.numericDate, "asset": b.asset}).ParseFiles(paths...)
}

// contentFuncs mark content that is in another language than the page (WCAG
// 3.1.2): contentLang is the attribute for an element with content only,
// inContent wraps content that shares its element with texts of the page. Both
// take the language of the content, without one it is that of the instance.
func (b *builder) contentFuncs() template.FuncMap {
	attrOf := func(tags []string) string {
		lang := b.content
		if len(tags) > 0 && tags[0] != "" {
			lang = tags[0]
		}
		if langtag.Same(lang, b.lang.Tag) {
			return ""
		}
		return ` lang="` + template.HTMLEscapeString(lang) + `"`
	}
	return template.FuncMap{
		"contentLang": func(tags ...string) template.HTMLAttr {
			return template.HTMLAttr(attrOf(tags)) //nolint:gosec // the value is escaped above
		},
		"inContent": func(s string, tags ...string) any {
			attr := attrOf(tags)
			if attr == "" || s == "" {
				return s
			}
			return template.HTML("<span" + attr + ">" + template.HTMLEscapeString(s) + "</span>") //nolint:gosec // both parts are escaped
		},
	}
}

// numericDate is a day (YYYY-MM-DD) in digits, "" for anything else.
func (b *builder) numericDate(day string) string {
	t, err := time.Parse("2006-01-02", day)
	if err != nil {
		return ""
	}
	return b.texts.NumericDate(t)
}

func (b *builder) siteURL() string { return strings.TrimRight(b.inst.Config.BaseURL, "/") }

// abs is the absolute URL of a path within the language of b, "" without a
// baseUrl.
func (b *builder) abs(rel string) string {
	if b.siteURL() == "" {
		return ""
	}
	return b.siteURL() + "/" + b.lang.Prefix + rel
}

// staticPage is the part that all static pages of the language have in common.
// path is that of the page within its language.
func (b *builder) staticPage(path string) *staticPage {
	c := b.inst.Config
	p := &staticPage{Config: c, pageLinks: b.links(path), Logo: b.logo, SiteURL: b.siteURL(),
		Canonical:    b.abs(path),
		HasPlaces:    fileExists(filepath.Join(b.inst.Dir, places.FileName)),
		CustomScript: fileExists(filepath.Join(b.out, CustomScriptFile)),
		Generated:    b.texts.DateAndTime(b.clk.LocalNow())}
	if p.Title == "" {
		p.Title = p.Name
	}
	p.Version = footerVersion(c)
	p.Imprint = relToRoot(p.Assets, c.ImprintURL)
	p.Privacy = relToRoot(p.Assets, c.PrivacyURL)
	return p
}
