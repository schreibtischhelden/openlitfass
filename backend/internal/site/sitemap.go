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
// URLs, so without baseUrl nothing is written. events are the static event
// pages to list (nil when static pages are off: only the start page).
//
//nolint:revive // existing code over the size and complexity limits, reduced on its next change (#238)
func buildSitemap(inst instance.Instance, out string, events []staticEvent, withPages bool, placeIDs []string, clk model.Clock, l *slog.Logger) error {
	siteURL := strings.TrimRight(inst.Config.BaseURL, "/")
	if siteURL == "" {
		l.Warn("sitemap: no baseUrl in instance.json, skipped")
		return nil
	}
	if err := writeSitemap(filepath.Join(out, "sitemap.xml"), siteURL, events, withPages, placeIDs, clk.Today()); err != nil {
		return fmt.Errorf("sitemap.xml: %w", err)
	}
	robots := filepath.Join(out, "robots.txt")
	if _, err := os.Stat(robots); errors.Is(err, fs.ErrNotExist) {
		body := "User-agent: *\nAllow: /\n\nSitemap: " + siteURL + "/sitemap.xml\n"
		if err := os.WriteFile(robots, []byte(body), 0o644); err != nil {
			return err
		}
	}
	l.Debug("sitemap written", slog.Int("event_pages", len(events)))
	return nil
}

// The sitemap is plain sitemaps.org XML without a stylesheet: browsers show
// their XML tree view (Firefox replaces it with the stylesheet's output, or
// with bare text when XSLT is blocked, and browsers are dropping XSLT). A
// readable list for people is termine/. An XSL version (with event details
// in an own namespace) is in the git history (commit ab98aff), for a later
// JavaScript-only variant (e.g. via an XSLT polyfill).

type sitemapURL struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod,omitempty"`
}

type sitemapSet struct {
	XMLName xml.Name     `xml:"urlset"`
	XMLNS   string       `xml:"xmlns,attr"`
	URLs    []sitemapURL `xml:"url"`
}

// writeSitemap writes the sitemap; today is the lastmod of the start page.
//
//nolint:revive // existing code over the size and complexity limits, reduced on its next change (#238)
func writeSitemap(path, siteURL string, events []staticEvent, withPages bool, placeIDs []string, today string) error {
	set := sitemapSet{XMLNS: "http://www.sitemaps.org/schemas/sitemap/0.9", URLs: []sitemapURL{
		{Loc: siteURL + "/", LastMod: today},
	}}
	if withPages {
		set.URLs = append(set.URLs, sitemapURL{Loc: siteURL + "/" + StaticDir + "/", LastMod: today})
	}
	for _, e := range events {
		set.URLs = append(set.URLs, sitemapURL{Loc: siteURL + "/" + StaticDir + "/" + e.Page})
	}
	if withPages && len(placeIDs) > 0 {
		set.URLs = append(set.URLs, sitemapURL{Loc: siteURL + "/" + PlacesDir + "/", LastMod: today})
		for _, id := range placeIDs {
			set.URLs = append(set.URLs, sitemapURL{Loc: siteURL + "/" + PlacesDir + "/" + id + ".html"})
		}
	}
	data, err := xml.MarshalIndent(set, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append([]byte(xml.Header), append(data, '\n')...), 0o644)
}
