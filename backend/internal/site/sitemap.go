package site

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
)

// sitemap writes sitemap.xml and, unless the instance brings its own
// (site/robots.txt), a robots.txt pointing to it. Sitemaps need absolute
// URLs, so without baseUrl nothing is written. pages are the static pages
// to list, nil when static pages are off: then only the start page.
func (b *builder) sitemap(pages *sitemapPages) error {
	siteURL := b.siteURL()
	if siteURL == "" {
		b.l.Warn("sitemap: no baseUrl in instance.json, skipped")
		return nil
	}
	if err := writeSitemap(filepath.Join(b.out, "sitemap.xml"), siteURL, b.langs, pages, b.clk.Today()); err != nil {
		return fmt.Errorf("sitemap.xml: %w", err)
	}
	if b.rootPath() != "/" {
		b.l.Info("robots.txt is only read at the root of the host: name the sitemap there", slog.String("sitemap", siteURL+"/sitemap.xml"))
	}
	robots := filepath.Join(b.out, "robots.txt")
	if _, err := os.Stat(robots); errors.Is(err, fs.ErrNotExist) {
		body := "User-agent: *\nAllow: /\n\nSitemap: " + siteURL + "/sitemap.xml\n"
		if err := os.WriteFile(robots, []byte(body), 0o644); err != nil {
			return err
		}
	}
	events := 0
	if pages != nil {
		events = len(pages.events)
	}
	b.l.Debug("sitemap written", slog.Int("event_pages", events))
	return nil
}

// The sitemap is plain sitemaps.org XML without a stylesheet: browsers show
// their XML tree view (Firefox replaces it with the stylesheet's output, or
// with bare text when XSLT is blocked, and browsers are dropping XSLT). A
// readable list for people is the event directory (termine/, events/). An XSL version (with event details
// in an own namespace) is in the git history (commit ab98aff), for a later
// JavaScript-only variant (e.g. via an XSLT polyfill).

// sitemapPages are the static pages a sitemap lists besides the start
// page and the overview pages: the event, month and place pages.
type sitemapPages struct {
	events   []staticEvent
	months   []staticMonth
	placeIDs []string
}

type sitemapURL struct {
	Loc     string        `xml:"loc"`
	LastMod string        `xml:"lastmod,omitempty"`
	Links   []sitemapLink `xml:"xhtml:link"`
}

// sitemapLink names a language version of a page.
type sitemapLink struct {
	Rel  string `xml:"rel,attr"`
	Lang string `xml:"hreflang,attr"`
	Href string `xml:"href,attr"`
}

type sitemapSet struct {
	XMLName xml.Name     `xml:"urlset"`
	XMLNS   string       `xml:"xmlns,attr"`
	XHTML   string       `xml:"xmlns:xhtml,attr,omitempty"` // only with xhtml:link
	URLs    []sitemapURL `xml:"url"`
}

// writeSitemap writes the sitemap with one entry per language version of a
// page, each naming all versions (alternatesOf). today is the lastmod of the
// start page and the overview pages. pages is nil when static pages are off.
func writeSitemap(path, siteURL string, langs []siteLanguage, pages *sitemapPages, today string) error {
	set := sitemapSet{XMLNS: "http://www.sitemaps.org/schemas/sitemap/0.9"}
	if len(langs) > 1 {
		set.XHTML = "http://www.w3.org/1999/xhtml"
	}
	add := func(lastMod string, sub func(Dirs) string) {
		alternates := alternatesOf(langs, siteURL, sub)
		links := make([]sitemapLink, 0, len(alternates))
		for _, a := range alternates {
			links = append(links, sitemapLink{Rel: "alternate", Lang: a.Lang, Href: a.URL})
		}
		for _, l := range langs {
			set.URLs = append(set.URLs, sitemapURL{Loc: siteURL + "/" + l.Prefix + sub(l.Dirs), LastMod: lastMod, Links: links})
		}
	}
	add(today, func(Dirs) string { return "" })
	if pages == nil {
		return writeSitemapFile(path, set)
	}
	add(today, func(d Dirs) string { return d.Events + "/" })
	for _, m := range pages.months {
		if len(m.Events) > 0 {
			add(today, func(d Dirs) string { return d.Events + "/" + m.Slug + "/" })
		}
	}
	for _, e := range pages.events {
		add("", func(d Dirs) string { return d.Events + "/" + e.Page })
	}
	if len(pages.placeIDs) > 0 {
		add(today, func(d Dirs) string { return d.Places + "/" })
		for _, id := range pages.placeIDs {
			add("", func(d Dirs) string { return d.Places + "/" + id + ".html" })
		}
	}
	return writeSitemapFile(path, set)
}

func writeSitemapFile(path string, set sitemapSet) error {
	data, err := xml.MarshalIndent(set, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append([]byte(xml.Header), append(data, '\n')...), 0o644)
}
