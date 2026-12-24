package site

import (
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
	"openlitfass/backend/internal/model"
)

// builder is what every step of a Build needs.
type builder struct {
	inst   instance.Instance
	webDir string
	out    string
	clk    model.Clock     // "today" and the zone of the pages
	texts  *i18n.Catalogue // in the language of the instance
	logo   template.HTML
	l      *slog.Logger
}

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

func (b *builder) parse(paths ...string) (*template.Template, error) {
	return template.New(filepath.Base(paths[0])).Funcs(b.texts.Funcs()).Funcs(template.FuncMap{"numericDate": b.numericDate}).ParseFiles(paths...)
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

// abs is the absolute URL of a path of the site, "" without a baseUrl.
func (b *builder) abs(rel string) string {
	if b.siteURL() == "" {
		return ""
	}
	return b.siteURL() + "/" + rel
}

// staticPage is the part that all static pages have in common.
func (b *builder) staticPage() staticPage {
	c := b.inst.Config
	p := staticPage{Config: c, Logo: b.logo, SiteURL: b.siteURL(), Root: "../",
		CustomScript: fileExists(filepath.Join(b.out, CustomScriptFile)),
		Generated:    b.texts.DateAndTime(b.clk.LocalNow())}
	if p.Title == "" {
		p.Title = p.Name
	}
	p.Version = footerVersion(c)
	p.Imprint = relToRoot(p.Root, c.ImprintURL)
	p.Privacy = relToRoot(p.Root, c.PrivacyURL)
	return p
}
