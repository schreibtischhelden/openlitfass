package site

import (
	"bytes"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/writer"
)

// Static pages: besides the JavaScript app, build-site renders plain HTML
// for search engines, link previews (Open Graph) and visitors without
// JavaScript:
//
//	termine/index.html       all upcoming events, grouped by day
//	termine/<id>.html        one page per event (with schema.org JSON-LD)
//	sitemap.xml, robots.txt  only with baseUrl (sitemaps need absolute URLs)
//
// The templates live in <webDir>/templates/ and are not copied to the
// output themselves.

// StaticDir is the output subdirectory of the static event pages. The
// frontend links shared events to StaticDir/<id>.html.
const StaticDir = "termine"

const templatesDir = "templates"

// validPageID limits which event IDs become file names: the slugs of
// merge.EventID and of the inbox, the latter with "@<date>" for repeating
// files. Anything else is skipped instead of escaped, so a page name can
// never leave StaticDir.
var validPageID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,150}(@[0-9]{4}-[0-9]{2}-[0-9]{2})?$`)

type staticEvent struct {
	model.Event
	Page      string // file name inside StaticDir
	DateLong  string // "Samstag, 21. November 2026"
	DateShort string // "Sa 21.11."
	TimeText  string // "19:00 – 21:00 Uhr", "ganztägig"
	PriceText string
	MapURL    string
	// Lat/Lon place the map snippet: the event's own coordinates, else
	// those of the matched place (withPlaceGeo). Both nil = no map.
	Lat, Lon *float64
	Summary  string // short plain text for meta description / list
}

type staticDay struct {
	Heading string
	Events  []staticEvent
}

type staticPage struct {
	instance.Config
	Logo         template.HTML
	SiteURL      string // BaseURL without trailing slash, "" if unset
	Root         string // relative path from the page to the site root
	CustomScript bool   // site/custom-script.js exists
	Canonical    string // absolute URL of this page, "" without BaseURL
	PageTitle    string
	MetaDesc     string
	Event        *staticEvent
	JSONLD       map[string]any
	Days         []staticDay
	Count        int
	Place        *staticPlace       // place page
	PlaceGroups  []staticPlaceGroup // places list page
	Imprint      string             // ImprintURL / PrivacyURL relative to this page
	Privacy      string
	Generated    string
	Version      string // openLitfass version for the footer, "" unless showVersion
}

// buildStatic writes the static pages (termine/) into out.
// Missing templates (an older or customised web dir) only skip the pages.
// clk gives the "Stand" line and the zone of the structured data.
//
//nolint:funlen,revive // existing code over the size and complexity limits, reduced on its next change (#238)
func buildStatic(inst instance.Instance, webDir, out string, logo template.HTML, events []staticEvent, clk model.Clock, l *slog.Logger) error {
	tdir := filepath.Join(webDir, templatesDir)
	if _, err := os.Stat(filepath.Join(tdir, "event.html")); errors.Is(err, fs.ErrNotExist) {
		l.Warn("static pages: no templates, skipped", slog.String("dir", tdir))
		return nil
	}
	tmpl, err := template.ParseFiles(filepath.Join(tdir, "event.html"), filepath.Join(tdir, "list.html"), filepath.Join(tdir, "layout.html"))
	if err != nil {
		return err
	}

	siteURL := strings.TrimRight(inst.Config.BaseURL, "/")
	abs := func(rel string) string {
		if siteURL == "" {
			return ""
		}
		return siteURL + "/" + rel
	}
	base := staticPage{Config: inst.Config, Logo: logo, SiteURL: siteURL, Root: "../",
		CustomScript: fileExists(filepath.Join(out, CustomScriptFile)),
		Generated:    clk.LocalNow().Format("02.01.2006, 15:04")}
	if base.Title == "" {
		base.Title = base.Name
	}
	base.Version = footerVersion(inst.Config)
	base.Imprint = relToRoot(base.Root, inst.Config.ImprintURL)
	base.Privacy = relToRoot(base.Root, inst.Config.PrivacyURL)

	dir := filepath.Join(out, StaticDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	var r pageRenderer

	// List page.
	lp := base
	lp.PageTitle = "Alle Termine – " + base.Name
	lp.MetaDesc = base.Description
	lp.Canonical = abs(StaticDir + "/")
	lp.Days = groupDays(events)
	lp.Count = len(events)
	if err := r.render(tmpl, "list.html", lp, filepath.Join(dir, "index.html")); err != nil {
		return fmt.Errorf("termine/index.html: %w", err)
	}

	// Event pages.
	for i := range events {
		ev := &events[i]
		p := base
		p.Event = ev
		p.PageTitle = ev.Title + " – " + ev.DateLong + " – " + base.Name
		p.MetaDesc = ev.Summary
		p.Canonical = abs(StaticDir + "/" + ev.Page)
		p.JSONLD = eventJSONLD(*ev, p.Canonical, clk.Loc)
		if err := r.render(tmpl, "event.html", p, filepath.Join(dir, ev.Page)); err != nil {
			return fmt.Errorf("%s: %w", ev.Page, err)
		}
		if err := writeAliasPages(&r, dir, *ev, p.Canonical); err != nil {
			return err
		}
	}

	l.Debug("static pages written", slog.Int("events", len(events)))
	return nil
}

// loadStaticEvents reads data/events.json: upcoming events (from today of clk on)
// whose ID is usable as file name, sorted by date and time.
func loadStaticEvents(inst instance.Instance, clk model.Clock, l *slog.Logger) ([]staticEvent, error) {
	all, err := writer.LoadPrevious(inst.EventsOutput())
	if err != nil {
		return nil, fmt.Errorf("load events: %w", err)
	}
	today := clk.Today()
	var events []staticEvent
	for _, e := range all {
		if e.Date < today {
			continue
		}
		if !validPageID.MatchString(e.ID) {
			l.Warn("static pages: event id not usable as file name, skipped", logging.Text("id", e.ID))
			continue
		}
		events = append(events, newStaticEvent(e))
	}
	sort.SliceStable(events, func(i, j int) bool {
		a, b := events[i], events[j]
		if a.Date != b.Date {
			return a.Date < b.Date
		}
		return a.StartTime < b.StartTime
	})
	return events, nil
}

// startDay is what index.html shows before (or without) JavaScript: today's
// events, or - if today has none - the next day that has events.
type startDay struct {
	staticDay
	IsToday bool
	More    int // upcoming events not shown
}

func newStartDay(events []staticEvent, clk model.Clock) *startDay {
	days := groupDays(events)
	if len(days) == 0 {
		return nil
	}
	today := clk.Today()
	return &startDay{staticDay: days[0], IsToday: days[0].Events[0].Date == today,
		More: len(events) - len(days[0].Events)}
}

// pageRenderer renders one page at a time into a buffer that it reuses, so
// that a build writes each of its many pages with a single call instead of
// one system call per template fragment. Not safe for concurrent use.
type pageRenderer struct{ buf bytes.Buffer }

// render executes the template name of t and writes the result to dst. A
// template that fails leaves dst untouched.
func (r *pageRenderer) render(t *template.Template, name string, data any, dst string) error {
	r.buf.Reset()
	if err := t.ExecuteTemplate(&r.buf, name, data); err != nil {
		return err
	}
	return os.WriteFile(dst, r.buf.Bytes(), 0o666) //nolint:gosec // public web page, the umask applies
}

// aliasPage forwards an earlier event id (model.Event.Aliases) to the
// event's page, so links shared before a fuzzy merge keep working.
var aliasPage = template.Must(template.New("alias").Parse(`<!DOCTYPE html>
<html lang="de">
<head>
<meta charset="UTF-8">
<title>{{.Title}}</title>
<meta name="robots" content="noindex">
{{if .Canonical}}<link rel="canonical" href="{{.Canonical}}">{{end}}
<meta http-equiv="refresh" content="0; url={{.Page}}">
</head>
<body>
<p><a href="{{.Page}}">{{.Title}}</a></p>
</body>
</html>
`))

func writeAliasPages(r *pageRenderer, dir string, ev staticEvent, canonical string) error {
	for _, a := range ev.Aliases {
		if !validPageID.MatchString(a) || a == "index" {
			continue
		}
		data := struct{ Title, Page, Canonical string }{ev.Title, ev.Page, canonical}
		if err := r.render(aliasPage, "alias", data, filepath.Join(dir, a+".html")); err != nil {
			return fmt.Errorf("%s.html: %w", a, err)
		}
	}
	return nil
}

func newStaticEvent(e model.Event) staticEvent {
	se := staticEvent{Event: e, Page: e.ID + ".html", DateLong: longDateDE(e.Date), DateShort: shortDateDE(e.Date)}
	switch {
	case e.StartTime != "" && e.EndTime != "":
		se.TimeText = e.StartTime + " – " + e.EndTime + " Uhr"
	case e.StartTime != "":
		se.TimeText = e.StartTime + " Uhr"
	default:
		se.TimeText = "ganztägig"
	}
	se.PriceText = priceTextDE(e.Price)
	if e.Location.Lat != nil && e.Location.Lng != nil {
		se.Lat, se.Lon = e.Location.Lat, e.Location.Lng
	}
	if q := firstNonEmpty(e.Location.Address, e.Location.Name); q != "" {
		se.MapURL = "https://www.openstreetmap.org/search?query=" + urlQueryEscape(q)
	}
	parts := []string{se.DateLong + ", " + se.TimeText}
	if e.Location.Name != "" {
		parts = append(parts, e.Location.Name)
	}
	sum := strings.Join(parts, " · ")
	switch {
	case e.Postponed:
		sum = "Verschoben: " + sum
	case e.Cancelled:
		sum = "Abgesagt: " + sum
	case e.SoldOut:
		sum = "Ausverkauft: " + sum
	}
	if d := strings.Join(strings.Fields(e.Description), " "); d != "" {
		sum += ". " + truncate(d, 150)
	}
	se.Summary = sum
	return se
}

func groupDays(events []staticEvent) []staticDay {
	var days []staticDay
	for _, e := range events {
		if len(days) == 0 || days[len(days)-1].Events[0].Date != e.Date {
			days = append(days, staticDay{Heading: e.DateLong})
		}
		days[len(days)-1].Events = append(days[len(days)-1].Events, e)
	}
	return days
}

// relToRoot makes a site-relative link from the instance config (e.g.
// "impressum.html") work from a page root levels below the site root;
// absolute URLs, mailto: and fragment links stay as they are.
func relToRoot(root, u string) string {
	if u == "" || strings.Contains(u, ":") || strings.HasPrefix(u, "/") || strings.HasPrefix(u, "#") {
		return u
	}
	return root + u
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

// truncate cuts like textclean.Truncate, but only at a space and without
// trimming punctuation before the " …". It stays as it is so that the
// meta descriptions of pages already built do not change.
func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	cut := string(r[:n])
	if i := strings.LastIndex(cut, " "); i > n/2 {
		cut = cut[:i]
	}
	return cut + " …"
}

func urlQueryEscape(s string) string {
	return strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
}
