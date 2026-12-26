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
// to list besides the pages of the app, none when those are off.
func (b *builder) sitemap(pages sitemapPages) error {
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
	b.l.Debug("sitemap written", slog.Int("event_pages", len(pages.events)))
	return nil
}

// The sitemap is plain sitemaps.org XML without a stylesheet: browsers show
// their XML tree view (Firefox replaces it with the stylesheet's output, or
// with bare text when XSLT is blocked, and browsers are dropping XSLT). A
// readable list for people is the page of the events. An XSL version (with event
// details in an own namespace) is in the git history (commit ab98aff), for a
// later JavaScript-only variant (e.g. via an XSLT polyfill).

// sitemapPages is what a sitemap lists: whether the app has the places, and
// the static pages of the events, months and places.
type sitemapPages struct {
	hasPlaces bool
	events    []staticEvent
	months    []staticMonth
	placeIDs  []string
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
// pages that change with the day. The views that show only what the device of a
// visitor holds are left out, and so is the free period, which is nothing
// without its days.
func writeSitemap(path, siteURL string, langs []siteLanguage, pages sitemapPages, today string) error {
	set := sitemapSet{XMLNS: "http://www.sitemaps.org/schemas/sitemap/0.9"}
	if len(langs) > 1 {
		set.XHTML = "http://www.w3.org/1999/xhtml"
	}
	add := func(lastMod, page string) {
		alternates := alternatesOf(langs, siteURL, page)
		links := make([]sitemapLink, 0, len(alternates))
		for _, a := range alternates {
			links = append(links, sitemapLink{Rel: "alternate", Lang: a.Lang, Href: a.URL})
		}
		for _, l := range langs {
			set.URLs = append(set.URLs, sitemapURL{Loc: siteURL + "/" + l.Prefix + page, LastMod: lastMod, Links: links})
		}
	}
	add(today, eventsDir+"/")
	add(today, "weekend/")
	if pages.hasPlaces {
		add(today, placesDir+"/")
	}
	add("", "about/")
	for _, m := range pages.months {
		if len(m.Events) > 0 {
			add(today, eventsDir+"/"+m.Slug+"/")
		}
	}
	for _, e := range pages.events {
		add("", eventsDir+"/"+e.Page)
	}
	for _, id := range pages.placeIDs {
		add("", placesDir+"/"+id+".html")
	}
	data, err := xml.MarshalIndent(set, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append([]byte(xml.Header), append(data, '\n')...), 0o644)
}
