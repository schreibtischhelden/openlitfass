package site

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"openlitfass/backend/internal/categories"
	"openlitfass/backend/internal/instance"
)

// Embedding: with SiteOptions.Embed, build-site renders embed.html, a slim
// list of the upcoming events that other websites show in an iframe:
//
//	<iframe src="https://termine.musterstadt.example/embed.html?kategorie=Musik&tage=14"></iframe>
//
// The list is pre-rendered (no events.json download, readable without
// JavaScript); js/embed.js applies the filters from the URL (kategorie,
// ort, beginn, tage, anzahl) and the look (design, akzent) on the visitor's side,
// so it works on static hosting such as GitHub Pages. Unlike the app, the
// page loads no instance script (custom-script.js), stores nothing and
// registers no service worker: on a third-party site it must not track.
//
// The page holds the next embedDays days. The days after them are in
// embed-later.html, made from the same template: embed.js adds them only when
// beginn and tage ask for them, such as for a festival next summer.
//
// With calendar feeds (feeds.go) the footer offers a subscribe link: to the
// feed of the one category or place the embed is filtered by, else to
// kalender/alle.ics. embed.js picks the feed and turns the link into
// webcal://; without JavaScript it points to alle.ics over https.

// EmbedFile is the embeddable page in the output root.
const EmbedFile = "embed.html"

// embedLaterFile holds the days after those of EmbedFile, next to it. The name
// is known to js/embed.js.
const embedLaterFile = "embed-later.html"

const (
	// embedDays is how far ahead embed.html lists events.
	embedDays = 60
	// maxEmbedEvents caps the events rendered into embed.html, so a busy
	// instance doesn't ship a page of several megabytes to every host. The
	// day that reaches it is still listed completely.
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
	pageLinks
	Days   []embedDay
	Icons  []embedIcon
	Later  string // first day in embedLaterFile, "" = there is none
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

// embed writes embed.html into out. events are the upcoming events
// (loadStaticEvents) with their places assigned. A missing template (an
// older or customised web dir) only skips the page. The clock decides the
// embedDays window.
func (b *builder) embed(events []staticEvent, feeds *feedIndex) error {
	tmpl, err := b.template("embed.html")
	if err != nil || tmpl == nil {
		return err
	}
	cats, err := loadCategoryEntries(filepath.Join(b.out, "data", "categories.json"))
	if err != nil {
		return err
	}
	until := b.clk.LocalNow().AddDate(0, 0, embedDays).Format("2006-01-02")
	p := embedPage{Config: b.inst.Config, AppURL: "./", TimeZone: b.inst.Location.String(),
		pageLinks: b.links(func(Dirs) string { return EmbedFile })}
	// Another website chose the address: no detection.
	p.Detect = ""
	if err := p.setFeeds(feeds); err != nil {
		return err
	}
	n := embedCut(events, until)
	// The icons are shared: an event of the later days refers to those of the
	// page that embed.js adds it to.
	iconIDs := map[string]string{} // category -> symbol id
	p.Days = p.embedDays(events[:n], cats, iconIDs)
	laterDays := p.embedDays(events[n:], cats, iconIDs)
	if len(laterDays) > 0 {
		p.Later = laterDays[0].Date
	}
	if err := (&pageRenderer{}).render(tmpl, "embed.html", p, filepath.Join(b.dir(), EmbedFile)); err != nil {
		return fmt.Errorf("%s: %w", EmbedFile, err)
	}
	b.l.Debug("embed written", slog.Int("events", n), slog.Int("later_events", len(events)-n))
	if p.Later == "" {
		return nil
	}
	p.Days, p.Later = laterDays, ""
	if err := (&pageRenderer{}).render(tmpl, "embed.html", p, filepath.Join(b.dir(), embedLaterFile)); err != nil {
		return fmt.Errorf("%s: %w", embedLaterFile, err)
	}
	return nil
}

// embedCut returns how many of the sorted events go into embed.html: whole
// days before until, up to the day that reaches maxEmbedEvents.
func embedCut(events []staticEvent, until string) int {
	for i, e := range events {
		isNewDay := i == 0 || events[i-1].Date != e.Date
		if isNewDay && (e.Date >= until || i >= maxEmbedEvents) {
			return i
		}
	}
	return len(events)
}

// embedDays groups the sorted events by day. The icon of a category not yet
// in iconIDs is added to p.Icons.
func (p *embedPage) embedDays(events []staticEvent, cats map[string]categories.Entry, iconIDs map[string]string) []embedDay {
	var days []embedDay
	for _, e := range events {
		if len(days) == 0 || days[len(days)-1].Date != e.Date {
			days = append(days, embedDay{Date: e.Date, Heading: e.DateLong})
		}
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
		d := &days[len(days)-1]
		d.Events = append(d.Events, ee)
	}
	return days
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
	p.Feed = p.Assets + f.All
	if f.Places != "" {
		p.FeedPlaces = p.Assets + f.Places
	}
	cats := make(map[string]string, len(f.Categories))
	for name, path := range f.Categories {
		cats[strings.ToLower(name)] = p.Assets + path
	}
	data, err := json.Marshal(cats)
	if err != nil {
		return err
	}
	p.FeedCategories = string(data)
	return nil
}
