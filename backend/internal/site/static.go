package site

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"openlitfass/backend/internal/i18n"
	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/writer"
)

// Static pages: besides the JavaScript app, build-site renders plain HTML
// for search engines, link previews (Open Graph) and visitors without
// JavaScript:
//
//	termine/index.html       the events of the next days (static_months.go)
//	termine/<month>/         one page per month, such as termine/2027-01/
//	termine/<id>.html        one page per event (with schema.org JSON-LD)
//	sitemap.xml, robots.txt  only with baseUrl (sitemaps need absolute URLs)
//
// The directory is named after the language (addresses.go): termine/ in
// German, events/ in English. The app links a shared event to it. The
// templates live in <webDir>/templates/ and are not copied to the output
// themselves.

const templatesDir = "templates"

type staticEvent struct {
	model.Event
	translatedFields
	Page string // file name inside the event directory
	// CategoryIcon has the paths of the category's icon, nil without one.
	CategoryIcon []string
	DateLong     string // "Samstag, 21. November 2026"
	DateShort    string // "Sa 21.11."
	DayShort     string // "Sa 21."
	TimeText     string // "19:00 – 21:00 Uhr", "ganztägig"
	PriceText    string
	MapURL       string
	// The place: the name from the event, else that of its place; the address
	// without the name in front; the page of the place in the place
	// directory, "" without one (see setPlace).
	PlaceName, Address, PlacePage string
	// Lat/Lon place the map snippet: the event's own coordinates, else
	// those of the matched place (withPlaces). Both nil = no map.
	Lat, Lon *float64
	Summary  string // short plain text for meta description / list
}

// Month is the slug of the event's month page: "2027-01".
func (e staticEvent) Month() string {
	return e.Date[:min(len(e.Date), len("2006-01"))]
}

// ICS is the path of the event's calendar file from the site root (feeds.go).
func (e staticEvent) ICS() string { return FeedsDir + "/termin/" + e.ID + ".ics" }

// OtherOrganiser is the organiser, "" when it is the place: many venues are
// their own organiser, and the name is already there.
func (e staticEvent) OtherOrganiser() string {
	organiser := strings.TrimSpace(e.Organizer)
	if strings.EqualFold(organiser, strings.TrimSpace(e.PlaceName)) {
		return ""
	}
	return organiser
}

type staticDay struct {
	Date    string // YYYY-MM-DD, the anchor of the day
	Heading string // "Samstag, 21. November 2026"
	Short   string // "Sa 21."
	Events  []staticEvent
}

type staticPage struct {
	instance.Config
	pageLinks
	Dirs         Dirs
	Logo         template.HTML
	SiteURL      string // BaseURL without trailing slash, "" if unset
	Root         string // relative path from the page to the start page of its language
	CustomScript bool   // site/custom-script.js exists
	Canonical    string // absolute URL of this page, "" without BaseURL
	PageTitle    string
	MetaDesc     string
	Error        *errorInfo // error page, see errorpage.go
	JSONLD       map[string]any
	Section      string // entry of the navigation: "events" or "places"
	HasPlaces    bool   // the instance has place pages

	Event        *staticEvent // event page
	MonthName    string       // its month
	EventLink    string       // its own page, "" when that is this site
	EventSources []eventSource

	// List pages, see static_months.go.
	Heading, EmptyText string
	Days               []staticDay
	Count              int          // events, or places on their list
	AppHash            template.URL // address of the same days in the app
	Month              string       // slug of the month, "" on the list of the next days
	Months             []staticMonth
	Previous, Next     *staticMonth
	NextWithEvents     *staticMonth

	Place       *staticPlace       // place page
	PlaceGroups []staticPlaceGroup // places list page
	Imprint     string             // ImprintURL / PrivacyURL relative to this page
	Privacy     string
	Generated   string
	Version     string // openLitfass version for the footer, "" unless showVersion
}

// CurrentIn is the aria-current of an entry of the navigation: "page" on the
// page it leads to, "true" on those below it.
func (p *staticPage) CurrentIn(section string) string {
	switch {
	case p.Section != section:
		return ""
	case p.Event != nil || p.Place != nil || p.Month != "":
		return "true"
	}
	return "page"
}

// SectionURL is the address of an entry of the navigation: its static pages,
// on the error page of a site without them the view of the app.
func (p *staticPage) SectionURL(section string) string {
	hasPages := p.Error == nil || p.Error.StaticPages
	switch {
	case section == "places" && hasPages:
		return p.Root + p.Dirs.Places + "/"
	case section == "places":
		return p.Root + "#orte"
	case hasPages:
		return p.Root + p.Dirs.Events + "/"
	}
	return p.Root
}

// eventSource is a source of an event as the page names it.
type eventSource struct {
	Label   string
	IsInbox bool // entered by hand
}

// staticPages writes the static pages of the events.
// Missing templates (an older or customised web dir) only skip the pages.
func (b *builder) staticPages(events []staticEvent) error {
	tmpl, err := b.template("event.html", "layout.html")
	if err != nil || tmpl == nil {
		return err
	}
	eventsDir := b.lang.Dirs.Events
	at := func(page string) *staticPage {
		p := b.staticPage(func(d Dirs) string { return d.Events + "/" + page })
		p.Section = "events"
		return p
	}
	labels, err := b.sourceLabels()
	if err != nil {
		return err
	}

	dir := filepath.Join(b.dir(), eventsDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	r := b.renderer()

	if err := b.listPages(&r, dir, events, at); err != nil {
		return fmt.Errorf("%s: %w", eventsDir, err)
	}

	// Event pages.
	for i := range events {
		ev := &events[i]
		p := at(ev.Page)
		p.Event = ev
		p.PageTitle = ev.Title + " – " + ev.DateLong + " – " + p.Name
		p.MetaDesc = ev.Summary
		p.MonthName = dateText(ev.Date, b.monthName)
		p.EventLink = b.eventLink(ev.URL)
		p.EventSources = eventSources(ev.Event, labels)
		p.JSONLD = eventJSONLD(*ev, p.Canonical, b.clk.Loc, b.texts)
		p.JSONLD["inLanguage"] = inLanguage(ev, b.lang.Tag, b.langs[0].Tag)
		if err := r.render(tmpl, "event.html", p, filepath.Join(dir, ev.Page)); err != nil {
			return fmt.Errorf("%s: %w", ev.Page, err)
		}
		if err := writeAliasPages(&r, dir, p, *ev); err != nil {
			return err
		}
	}

	b.l.Debug("static pages written", slog.Int("events", len(events)))
	return nil
}

// eventLink is the address of an event's own page, "" for one that leads to
// this site: fetch gives events without a link one of those.
func (b *builder) eventLink(url string) string {
	if strings.HasPrefix(url, "#") || (b.siteURL() != "" && strings.HasPrefix(url, b.siteURL()+"/#")) {
		return ""
	}
	return url
}

// sourceLabels reads the names of the sources from data/sources.json (written
// by fetch), nil without the file.
func (b *builder) sourceLabels() (map[string]string, error) {
	path := filepath.Join(b.out, "data", "sources.json")
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var o writer.SourcesOutput
	if err := json.Unmarshal(data, &o); err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	labels := make(map[string]string, len(o.Sources))
	for _, s := range o.Sources {
		labels[s.Name] = s.Label
	}
	return labels, nil
}

// eventSources names every source of an event once, the one shown first.
func eventSources(e model.Event, labels map[string]string) []eventSource {
	names := e.Sources
	if len(names) == 0 && e.SourceName != "" {
		names = []string{e.SourceName}
	}
	var sources []eventSource
	for _, name := range names {
		s := eventSource{Label: firstNonEmpty(labels[name], name), IsInbox: name == "inbox"}
		if !slices.Contains(sources, s) {
			sources = append(sources, s)
		}
	}
	return sources
}

// loadStaticEvents reads data/events.json: upcoming events (from today on)
// whose ID is usable as file name, sorted by date and time.
func (b *builder) loadStaticEvents() ([]staticEvent, error) {
	all, err := writer.LoadPrevious(b.inst.EventsOutput())
	if err != nil {
		return nil, fmt.Errorf("load events: %w", err)
	}
	if b.lang.Prefix != "" {
		if err := writer.LoadTranslations(b.inst.DataDir(), all, []string{b.lang.Code}); err != nil {
			return nil, fmt.Errorf("load translations: %w", err)
		}
	}
	cats, err := loadCategoryEntries(filepath.Join(b.out, "data", "categories.json"))
	if err != nil {
		return nil, err
	}
	today := b.clk.Today()
	var events []staticEvent
	for _, e := range all {
		if e.Date < today {
			continue
		}
		// Ids unusable as file name are skipped instead of escaped, so a
		// page name can never leave the event directory.
		if !model.UsableID(e.ID) {
			b.l.Warn("static pages: event id not usable as file name, skipped", logging.Text("id", e.ID))
			continue
		}
		var fields translatedFields
		if b.lang.Prefix != "" {
			fields = translateEvent(&e, b.lang.Code)
		}
		se := newStaticEvent(e, b.texts)
		se.translatedFields = fields
		se.CategoryIcon = cats[e.Category].Icon
		events = append(events, se)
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
type pageRenderer struct {
	ctx context.Context // nil: never cancelled
	buf bytes.Buffer
}

// render executes the template name of t and writes the result to dst. A
// template that fails leaves dst untouched.
func (r *pageRenderer) render(t *template.Template, name string, data any, dst string) error {
	if r.ctx != nil && r.ctx.Err() != nil {
		return r.ctx.Err()
	}
	r.buf.Reset()
	if err := t.ExecuteTemplate(&r.buf, name, data); err != nil {
		return err
	}
	return os.WriteFile(dst, r.buf.Bytes(), 0o666)
}

// aliasPage forwards an earlier event id (model.Event.Aliases) to the
// event's page, so links shared before a fuzzy merge keep working.
var aliasPage = template.Must(template.New("alias").Parse(`<!DOCTYPE html>
<html lang="{{.Lang}}">
<head>
<meta charset="UTF-8">
<title>{{.Title}}</title>
<meta name="robots" content="noindex">
{{if .Canonical}}<link rel="canonical" href="{{.Canonical}}">{{end}}
<meta http-equiv="refresh" content="0; url={{.Page}}">
</head>
<body>
<p><a href="{{.Page}}"{{with .ContentLang}} lang="{{.}}"{{end}}>{{.Title}}</a></p>
</body>
</html>
`))

func writeAliasPages(r *pageRenderer, dir string, of *staticPage, ev staticEvent) error {
	contentLang := of.ContentLang
	if ev.Translated("title") {
		contentLang = ""
	}
	for _, a := range ev.Aliases {
		if !model.UsableID(a) || a == "index" {
			continue
		}
		data := struct{ Lang, ContentLang, Title, Page, Canonical string }{of.Language, contentLang, ev.Title, ev.Page, of.Canonical}
		if err := r.render(aliasPage, "alias", data, filepath.Join(dir, a+".html")); err != nil {
			return fmt.Errorf("%s.html: %w", a, err)
		}
	}
	return nil
}

func newStaticEvent(e model.Event, texts *i18n.Catalogue) staticEvent {
	se := staticEvent{Event: e, Page: e.ID + ".html",
		DateLong: dateText(e.Date, texts.LongDate), DateShort: dateText(e.Date, texts.ShortDate), DayShort: dateText(e.Date, texts.DayShort)}
	switch {
	case e.StartTime != "" && e.EndTime != "":
		se.TimeText = texts.T("time.range", "start", e.StartTime, "end", e.EndTime)
	case e.StartTime != "":
		se.TimeText = texts.T("time.at", "start", e.StartTime)
	default:
		se.TimeText = texts.T("time.allDay")
	}
	se.PriceText = priceText(e.Price, texts)
	se.setPlace(nil)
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
		sum = texts.T("backend.event.postponedTitle", "title", sum)
	case e.Cancelled:
		sum = texts.T("backend.event.cancelledTitle", "title", sum)
	case e.SoldOut:
		sum = texts.T("backend.event.soldOutTitle", "title", sum)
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
			days = append(days, staticDay{Date: e.Date, Heading: e.DateLong, Short: e.DayShort})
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
