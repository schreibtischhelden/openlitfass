package site

import (
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"time"
)

const (
	// listDays is how many days the list page shows; the months have the rest.
	listDays = 7
	// emptyMonths is how far ahead a month without events gets a page, so that
	// the months follow each other. Beyond that only months with events have
	// one: a single event years ahead must not make dozens of empty pages.
	emptyMonths = 12
)

// staticMonth is a month with a page of its own.
type staticMonth struct {
	Slug   string // directory below that of the events: "2027-01"
	Name   string // "January 2027"
	Events []staticEvent
	start  time.Time
}

// staticMonths splits events, sorted by date, by month: from the month of
// today to the last one with events.
func (b *builder) staticMonths(events []staticEvent) []staticMonth {
	var months []staticMonth
	add := func(start time.Time) {
		months = append(months, staticMonth{Slug: start.Format("2006-01"), Name: b.monthName(start), start: start})
	}
	now := b.clk.LocalNow()
	next := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	lastEmpty := next.AddDate(0, emptyMonths, 0)
	for _, e := range events {
		start, err := time.Parse("2006-01", e.Month())
		if err != nil {
			continue
		}
		for ; next.Before(start) && next.Before(lastEmpty); next = next.AddDate(0, 1, 0) {
			add(next)
		}
		if len(months) == 0 || months[len(months)-1].start.Before(start) {
			add(start)
			next = start.AddDate(0, 1, 0)
		}
		m := &months[len(months)-1]
		m.Events = append(m.Events, e)
	}
	return months
}

func (b *builder) monthName(start time.Time) string {
	return b.texts.T("backend.date.monthAndYear", "month", b.texts.Month(start.Month()), "year", start.Year())
}

// nextWithEvents returns the first of months that has events, nil for none.
func nextWithEvents(months []staticMonth) *staticMonth {
	for i := range months {
		if len(months[i].Events) > 0 {
			return &months[i]
		}
	}
	return nil
}

// listPages writes the list of the next days and a page per month. page
// returns a page at a path below the directory of the events.
func (b *builder) listPages(r *pageRenderer, dir string, events []staticEvent, page func(string) *staticPage) error {
	tmpl, err := b.template("list.html", "layout.html")
	if err != nil || tmpl == nil {
		return err
	}
	months := b.staticMonths(events)

	until := b.clk.LocalNow().AddDate(0, 0, listDays).Format("2006-01-02")
	n := 0
	for n < len(events) && events[n].Date < until {
		n++
	}
	lp := page("")
	lp.Heading = b.texts.T("backend.list.week")
	lp.EmptyText = b.texts.T("backend.list.weekEmpty")
	if len(events) == 0 {
		lp.EmptyText = b.texts.T("backend.list.empty")
	}
	lp.AppHash = template.URL("woche/" + b.clk.Today()) //nolint:gosec // a date
	lp.MetaDesc = lp.Description
	lp.setEvents(events[:n])
	lp.Months, lp.NextWithEvents = months, nextWithEvents(months)
	if err := r.render(tmpl, "list.html", lp, filepath.Join(dir, "index.html")); err != nil {
		return fmt.Errorf("index.html: %w", err)
	}

	for i := range months {
		m := &months[i]
		p := page(m.Slug + "/")
		p.Heading = b.texts.T("backend.list.month", "month", m.Name)
		p.EmptyText = b.texts.T("backend.list.monthEmpty")
		p.AppHash = template.URL(fmt.Sprintf("zeitraum/%s/%d", m.start.Format("2006-01-02"), m.start.AddDate(0, 1, -1).Day())) //nolint:gosec // dates and a number
		p.MetaDesc = p.Heading + ": " + b.texts.N("backend.eventCount", len(m.Events)) + " – " + p.Name
		p.setEvents(m.Events)
		p.Month, p.Months, p.NextWithEvents = m.Slug, months, nextWithEvents(months[i+1:])
		if i > 0 {
			p.Previous = &months[i-1]
		}
		if i+1 < len(months) {
			p.Next = &months[i+1]
		}
		monthDir := filepath.Join(dir, m.Slug)
		if err := os.MkdirAll(monthDir, 0o755); err != nil {
			return err
		}
		if err := r.render(tmpl, "list.html", p, filepath.Join(monthDir, "index.html")); err != nil {
			return fmt.Errorf("%s/index.html: %w", m.Slug, err)
		}
	}
	return nil
}

// setEvents fills the days of a list page and its title.
func (p *staticPage) setEvents(events []staticEvent) {
	p.PageTitle = p.Heading + " – " + p.Name
	p.Days = groupDays(events)
	p.Count = len(events)
}
