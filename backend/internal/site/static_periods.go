package site

import (
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Besides the months there is a page for every day, ISO week (Monday to
// Sunday) and weekend (Saturday and Sunday) with events, below the directory
// of the events:
//
//	events/2026-12-31/           the day
//	events/2026-W53/             the week, by its ISO year
//	events/2026-W53/weekend/     its weekend
//
// The names cannot collide with the pages of the months (2026-12/) or of the
// single events, which are files (<id>.html).

type periodKind string

const (
	dayKind     periodKind = "day"
	weekendKind periodKind = "weekend"
	weekKind    periodKind = "week"
)

const (
	isoDay     = "2006-01-02"
	daysOfWeek = 7
)

// period is a day, weekend or week with events.
type period struct {
	kind periodKind
	// week is that of the period, "2026-W53"; it sorts by time.
	week string
	path string // directory below that of the events, with "/"
	// from and to are the first and last day of the period, which need not have
	// events themselves.
	from, to time.Time
	events   []staticEvent
}

// periods are the pages besides the months, each list sorted by time.
type periods struct{ days, weekends, weeks []period }

// isoWeek is the week of d as in addresses: "2026-W53". The year is that of
// the week, not of the day.
func isoWeek(d time.Time) string {
	year, week := d.ISOWeek()
	return fmt.Sprintf("%04d-W%02d", year, week)
}

// monday is the first day of the week of d.
func monday(d time.Time) time.Time {
	return d.AddDate(0, 0, -(int(d.Weekday())+daysOfWeek-1)%daysOfWeek)
}

// periodsOf splits events, sorted by date, into days, weekends and weeks.
func periodsOf(events []staticEvent) periods {
	var p periods
	// add appends the events of a day to the last period of list when that is
	// the one at path, else to a new one.
	add := func(list *[]period, next period, events []staticEvent) {
		if n := len(*list); n == 0 || (*list)[n-1].path != next.path {
			*list = append(*list, next)
		}
		last := &(*list)[len(*list)-1]
		last.events = append(last.events, events...)
	}
	for _, day := range groupDays(events) {
		d, err := time.Parse(isoDay, day.Date)
		if err != nil {
			continue
		}
		week, first := isoWeek(d), monday(d)
		add(&p.days, period{kind: dayKind, week: week, path: day.Date + "/", from: d, to: d}, day.Events)
		add(&p.weeks, period{kind: weekKind, week: week, path: week + "/", from: first, to: first.AddDate(0, 0, daysOfWeek-1)}, day.Events)
		if d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
			add(&p.weekends, period{kind: weekendKind, week: week, path: week + "/weekend/",
				from: first.AddDate(0, 0, 5), to: first.AddDate(0, 0, 6)}, day.Events)
		}
	}
	return p
}

// atOrAfter is the first of list in or after week, else the last one; nil for
// an empty list.
func atOrAfter(list []period, week string) *period {
	if len(list) == 0 {
		return nil
	}
	i, _ := slices.BinarySearchFunc(list, week, func(p period, week string) int { return strings.Compare(p.week, week) })
	return &list[min(i, len(list)-1)]
}

// kindLink leads from a day, weekend or week to one of the other kinds.
type kindLink struct {
	Label   string // "Week"
	Date    string // which one, for screen readers
	Href    string
	Current bool // the page itself
}

// kindLinks are the links between day, weekend and week for the date of cur:
// its first day with events, the weekend of its week (else the next one with
// events, else the last one) and its week. base leads to the directory of the
// events. self tells that cur is the page itself.
func (b *builder) kindLinks(all periods, cur *period, base string, self bool) []kindLink {
	first := cur.events[0].Date
	var day *period
	if i := slices.IndexFunc(all.days, func(p period) bool { return p.events[0].Date == first }); i >= 0 {
		day = &all.days[i]
	}
	weekend := atOrAfter(all.weekends, cur.week)
	week := atOrAfter(all.weeks, cur.week)
	if self && cur.kind == weekendKind {
		weekend = cur
	}

	var links []kindLink
	for _, k := range []struct {
		label string
		to    *period
		kind  periodKind
	}{
		{b.texts.T("period.day"), day, dayKind},
		{b.texts.T("period.weekend"), weekend, weekendKind},
		{b.texts.T("backend.list.week"), week, weekKind},
	} {
		if k.to == nil {
			continue
		}
		links = append(links, kindLink{Label: k.label, Date: b.periodName(k.to), Href: base + k.to.path,
			Current: self && k.kind == cur.kind})
	}
	return links
}

// periodName is the short name of a period: "Fr 14.6.", "KW 24".
func (b *builder) periodName(p *period) string {
	if p.kind == weekKind {
		_, week := p.from.ISOWeek()
		return b.texts.T("backend.list.weekName", "week", week)
	}
	return b.texts.ShortDate(p.from)
}

// dateRange writes the days from and to out, the year of the first one only
// when it differs.
func (b *builder) dateRange(from, to time.Time) (string, string) {
	full := func(d time.Time) string {
		return b.texts.T("backend.date.dayMonthYear", "day", d.Day(), "month", b.texts.Month(d.Month()), "year", d.Year())
	}
	if from.Year() == to.Year() {
		return b.texts.T("backend.date.dayAndMonth", "day", from.Day(), "month", b.texts.Month(from.Month())), full(to)
	}
	return full(from), full(to)
}

func (b *builder) periodHeading(p *period) string {
	if p.kind == dayKind {
		return b.texts.T("backend.list.day", "day", b.texts.LongDate(p.from))
	}
	from, to := b.dateRange(p.from, p.to)
	if p.kind == weekendKind {
		return b.texts.T("backend.list.weekendOf", "from", from, "to", to)
	}
	_, week := p.from.ISOWeek()
	return b.texts.T("backend.list.weekOf", "week", week, "from", from, "to", to)
}

// appLink is the view of the app that shows the same days, and what follows
// "#" there.
func appLink(p *period) (view, hash string) {
	first := p.events[0].Date
	switch p.kind {
	case dayKind:
		return eventsDir, first
	case weekendKind:
		return "weekend", first
	}
	start, err := time.Parse(isoDay, first)
	if err != nil {
		return "period", first
	}
	return "period", fmt.Sprintf("%s/%d", first, int(p.to.Sub(start).Hours()/24)+1)
}

// periodSteps names the navigation between the pages of a kind and its ends.
var periodSteps = map[periodKind]struct{ label, previous, next string }{
	dayKind:     {"backend.list.daySteps", "backend.list.previousDay", "backend.list.nextDay"},
	weekendKind: {"backend.list.weekendSteps", "backend.list.previousWeekend", "backend.list.nextWeekend"},
	weekKind:    {"backend.list.weekSteps", "backend.list.previousWeek", "backend.list.nextWeek"},
}

// periodPages writes the pages of the days, weekends and weeks. page returns a
// page at a path below the directory of the events.
func (b *builder) periodPages(r *pageRenderer, dir string, events []staticEvent, page func(string) *staticPage) error {
	tmpl, err := b.template("list.html", "layout.html")
	if err != nil || tmpl == nil {
		return err
	}
	all := periodsOf(events)
	months := b.staticMonths(events)
	for _, list := range [][]period{all.days, all.weekends, all.weeks} {
		for i := range list {
			cur := &list[i]
			p := page(cur.path)
			base := strings.Repeat("../", strings.Count(cur.path, "/"))
			p.Heading = b.periodHeading(cur)
			p.MetaDesc = p.Heading + ": " + b.texts.N("backend.eventCount", len(cur.events)) + " – " + p.Name
			view, hash := appLink(cur)
			p.AppView, p.AppHash = view, template.URL(hash) //nolint:gosec // dates and a number
			p.setEvents(cur.events)
			p.OneDay = cur.kind == dayKind
			p.Months = months
			p.Kinds = b.kindLinks(all, cur, base, true)

			keys := periodSteps[cur.kind]
			step := func(to *period, key string) *stepLink {
				return &stepLink{Href: base + to.path, Name: b.periodName(to), Hidden: b.texts.T(key)}
			}
			nav := stepNav{Label: b.texts.T(keys.label)}
			if i > 0 {
				nav.Previous = step(&list[i-1], keys.previous)
			}
			if i+1 < len(list) {
				nav.Next = step(&list[i+1], keys.next)
			}
			p.Steps = &nav

			target := filepath.Join(dir, filepath.FromSlash(cur.path))
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			if err := r.render(tmpl, "list.html", p, filepath.Join(target, "index.html")); err != nil {
				return fmt.Errorf("%sindex.html: %w", cur.path, err)
			}
		}
	}
	return nil
}
