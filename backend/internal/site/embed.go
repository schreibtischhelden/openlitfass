package site

import (
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"openlitfass/backend/internal/categories"
	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/model"
)

// Embedding: with SiteOptions.Embed, build-site renders embed.html, a slim
// list of the upcoming events that other websites show in an iframe:
//
//	<iframe src="https://example.events/embed.html?kategorie=Musik&tage=14"></iframe>
//
// The list is pre-rendered (no events.json download, readable without
// JavaScript); js/embed.js applies the filters from the URL (kategorie,
// ort, tage, anzahl) and the look (design, akzent) on the visitor's side,
// so it works on static hosting such as GitHub Pages. Unlike the app, the
// page loads no instance script (custom-script.js), stores nothing and
// registers no service worker: on a third-party site it must not track.
//
// With calendar feeds (feeds.go) the footer offers a subscribe link: to the
// feed of the one category or place the embed is filtered by, else to
// kalender/alle.ics. embed.js picks the feed and turns the link into
// webcal://; without JavaScript it points to alle.ics over https.

// EmbedFile is the embeddable page in the output root.
const EmbedFile = "embed.html"

const (
	// embedDays is how far ahead embed.html lists events.
	embedDays = 60
	// maxEmbedEvents caps the events rendered into embed.html, so a busy
	// instance doesn't ship a page of several megabytes to every host.
	maxEmbedEvents = 500
)

type embedEvent struct {
	staticEvent
	// Filter is what the kategorie parameter matches: the main category
	// and its group, separated by "|" (as the app's category filter).
	Filter string
	IconID string // symbol of the main category's icon, "" = none
}

type embedDay struct {
	Date    string
	Heading string
	Events  []embedEvent
}

// embedIcon is a category icon, written once as an SVG symbol and
// referenced by the cards, so a long list doesn't repeat the paths.
type embedIcon struct {
	ID    string
	Paths []string
}

type embedPage struct {
	instance.Config
	Days   []embedDay
	Icons  []embedIcon
	More   int    // upcoming events beyond the rendered window or cap
	AppURL string // the full calendar; event links append #<id>
	// TimeZone is the instance's zone, in which embed.js computes "today".
	TimeZone string
	// Feed is the subscribe link's fallback (kalender/alle.ics), "" = no
	// feeds. FeedCategories maps lower-cased category names to their feed
	// (JSON, read by embed.js), FeedPlaces is the directory of the place
	// feeds.
	Feed           string
	FeedCategories string
	FeedPlaces     string
}

// buildEmbed writes embed.html into out. events are the upcoming events
// (loadStaticEvents) with their places assigned. A missing template (an
// older or customised web dir) only skips the page. clk decides the
// embedDays window.
//
//nolint:revive // existing code over the size and complexity limits, reduced on its next change (#238)
func buildEmbed(inst instance.Instance, webDir, out string, events []staticEvent, feeds *feedIndex, clk model.Clock, l *slog.Logger) error {
	path := filepath.Join(webDir, templatesDir, "embed.html")
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		l.Warn("embed: no template, skipped", slog.String("file", path))
		return nil
	}
	tmpl, err := template.ParseFiles(path)
	if err != nil {
		return err
	}
	cats, err := loadCategoryEntries(filepath.Join(out, "data", "categories.json"))
	if err != nil {
		return err
	}
	until := clk.LocalNow().AddDate(0, 0, embedDays).Format("2006-01-02")
	p := embedPage{Config: inst.Config, AppURL: "./", TimeZone: inst.Location.String()}
	if err := p.setFeeds(feeds); err != nil {
		return err
	}
	iconIDs := map[string]string{} // category -> symbol id
	n := 0
	for _, e := range events {
		if e.Date >= until || n == maxEmbedEvents {
			p.More++
			continue
		}
		n++
		if len(p.Days) == 0 || p.Days[len(p.Days)-1].Date != e.Date {
			p.Days = append(p.Days, embedDay{Date: e.Date, Heading: e.DateLong})
		}
		d := &p.Days[len(p.Days)-1]
		ee := newEmbedEvent(e, cats)
		if c, ok := cats[e.Category]; ok && len(c.Icon) > 0 {
			id, seen := iconIDs[e.Category]
			if !seen {
				id = "i" + strconv.Itoa(len(p.Icons))
				iconIDs[e.Category] = id
				p.Icons = append(p.Icons, embedIcon{ID: id, Paths: c.Icon})
			}
			ee.IconID = id
		}
		d.Events = append(d.Events, ee)
	}
	if err := (&pageRenderer{}).render(tmpl, "embed.html", p, filepath.Join(out, EmbedFile)); err != nil {
		return fmt.Errorf("%s: %w", EmbedFile, err)
	}
	l.Debug("embed written", slog.Int("events", n), slog.Int("not_listed", p.More))
	return nil
}

func newEmbedEvent(e staticEvent, cats map[string]categories.Entry) embedEvent {
	ee := embedEvent{staticEvent: e}
	if e.Category == "" {
		return ee
	}
	filter := []string{e.Category}
	if c := cats[e.Category]; c.Group != "" {
		filter = append(filter, c.Group)
	}
	ee.Filter = strings.Join(filter, "|")
	return ee
}

// loadCategoryEntries reads data/categories.json (written by fetch) by
// name. Without the file, events keep their category but get no icon and
// no group.
func loadCategoryEntries(path string) (map[string]categories.Entry, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var f struct {
		Categories []categories.Entry `json:"categories"`
	}
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	m := make(map[string]categories.Entry, len(f.Categories))
	for _, c := range f.Categories {
		m[c.Name] = c
	}
	return m, nil
}

func (p *embedPage) setFeeds(f *feedIndex) error {
	if f == nil {
		return nil
	}
	p.Feed, p.FeedPlaces = f.All, f.Places
	cats := make(map[string]string, len(f.Categories))
	for name, path := range f.Categories {
		cats[strings.ToLower(name)] = path
	}
	data, err := json.Marshal(cats)
	if err != nil {
		return err
	}
	p.FeedCategories = string(data)
	return nil
}
