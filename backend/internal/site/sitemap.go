package site

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/model"
)

// buildSitemap writes sitemap.xml and, unless the instance brings its own
// (site/robots.txt), a robots.txt pointing to it. Sitemaps need absolute
// URLs, so without baseUrl nothing is written. pages are the static pages
// to list, nil when static pages are off: then only the start page.
func buildSitemap(inst instance.Instance, out string, pages *sitemapPages, clk model.Clock, l *slog.Logger) error {
	siteURL := strings.TrimRight(inst.Config.BaseURL, "/")
	if siteURL == "" {
		l.Warn("sitemap: no baseUrl in instance.json, skipped")
		return nil
	}
	if err := writeSitemap(filepath.Join(out, "sitemap.xml"), siteURL, pages, clk.Today()); err != nil {
		return fmt.Errorf("sitemap.xml: %w", err)
	}
	robots := filepath.Join(out, "robots.txt")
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
	l.Debug("sitemap written", slog.Int("event_pages", events))
	return nil
}

// The sitemap is plain sitemaps.org XML without a stylesheet: browsers show
// their XML tree view (Firefox replaces it with the stylesheet's output, or
// with bare text when XSLT is blocked, and browsers are dropping XSLT). A
// readable list for people is the event directory (termine/, events/). An XSL version (with event details
// in an own namespace) is in the git history (commit ab98aff), for a later
// JavaScript-only variant (e.g. via an XSLT polyfill).

// sitemapPages are the static pages a sitemap lists besides the start
// page: the event pages and the place pages.
type sitemapPages struct {
	dirs     Dirs // of the default language
	events   []staticEvent
	placeIDs []string
}

type sitemapURL struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod,omitempty"`
}

type sitemapSet struct {
	XMLName xml.Name     `xml:"urlset"`
	XMLNS   string       `xml:"xmlns,attr"`
	URLs    []sitemapURL `xml:"url"`
}

// writeSitemap writes the sitemap; today is the lastmod of the start page
// and the overview pages. pages is nil when static pages are off.
func writeSitemap(path, siteURL string, pages *sitemapPages, today string) error {
	set := sitemapSet{XMLNS: "http://www.sitemaps.org/schemas/sitemap/0.9", URLs: []sitemapURL{
		{Loc: siteURL + "/", LastMod: today},
	}}
	if pages == nil {
		return writeSitemapFile(path, set)
	}
	set.URLs = append(set.URLs, sitemapURL{Loc: siteURL + "/" + pages.dirs.Events + "/", LastMod: today})
	for _, e := range pages.events {
		set.URLs = append(set.URLs, sitemapURL{Loc: siteURL + "/" + pages.dirs.Events + "/" + e.Page})
	}
	if len(pages.placeIDs) > 0 {
		set.URLs = append(set.URLs, sitemapURL{Loc: siteURL + "/" + pages.dirs.Places + "/", LastMod: today})
		for _, id := range pages.placeIDs {
			set.URLs = append(set.URLs, sitemapURL{Loc: siteURL + "/" + pages.dirs.Places + "/" + id + ".html"})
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
