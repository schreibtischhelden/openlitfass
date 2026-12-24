package sources

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/days"
	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/openinghours"
	"openlitfass/backend/internal/places"
)

// An event over several days (an exhibition, a festival) is one event per day
// in openLitfass: with only its start date it would be dropped as past once
// that day is over. The days are the opening days, each with that day's
// hours, from the first of these that exists: the hours of the event, of its
// place (places.json) and of the source. Without any, every day is an all-day
// event.

// maxHoursSearch bounds the days searched for an opening day in a range; the
// weekly and seasonal patterns of opening hours repeat within a year.
const maxHoursSearch = 366

// HoursBook is what the sources of a run know about opening hours: the places
// with their hours and the days that are public holidays. A nil HoursBook
// knows neither.
type HoursBook struct {
	places   *places.File
	holidays []days.Pattern
}

// LoadHoursBook reads places.json and the holiday list it names from
// holidays.json. A broken file is logged and leaves that part out, so the
// sources still run.
func LoadHoursBook(placesFile, holidaysFile string, clk model.Clock, l *slog.Logger) *HoursBook {
	l = logging.OrDiscard(l)
	b := &HoursBook{}
	pl, err := places.Load(placesFile, clk)
	if err != nil {
		l.Warn("places file not usable, events over several days get no opening hours from it", slog.String("file", places.FileName), logging.Err(err))
		return b
	}
	if pl == nil {
		return b
	}
	b.places = pl
	if pl.PublicHolidays == "" {
		return b
	}
	lists, err := days.LoadLists(holidaysFile)
	if err == nil && lists[pl.PublicHolidays] == nil {
		err = fmt.Errorf("no day list %q", pl.PublicHolidays)
	}
	if err == nil {
		b.holidays, err = lists.Expand([]string{pl.PublicHolidays})
	}
	if err != nil {
		l.Warn("public holidays not usable, opening hours count them as ordinary days", slog.String("file", holidaysFile), logging.Err(err))
	}
	return b
}

func (b *HoursBook) isHoliday(d time.Time) bool {
	if b == nil {
		return false
	}
	for _, p := range b.holidays {
		if p.Matches(d) {
			return true
		}
	}
	return false
}

// placeHours are the opening hours of the place ev belongs to, or nil.
func (b *HoursBook) placeHours(ev model.Event) []openinghours.Rule {
	if b == nil || b.places == nil {
		return nil
	}
	if p, _ := b.places.PlaceFor(ev); p != nil {
		return p.HoursRules
	}
	return nil
}

// expander splits the events over several days of one source.
type expander struct {
	cfg   config.Source
	book  *HoursBook
	hours []openinghours.Rule // the source's own "hours"
	log   *slog.Logger
}

func newExpander(cfg config.Source, book *HoursBook, l *slog.Logger) (*expander, error) {
	x := &expander{cfg: cfg, book: book, log: logging.OrDiscard(l)}
	if strings.TrimSpace(cfg.Hours) == "" {
		return x, nil
	}
	rules, err := openinghours.Parse(cfg.Hours)
	if err != nil {
		return nil, fmt.Errorf("source %q: hours: %w", cfg.Name, err)
	}
	if openinghours.HasPH(rules) && (book == nil || book.places == nil || book.places.PublicHolidays == "") {
		return nil, fmt.Errorf("source %q: hours: %w", cfg.Name, errors.New(`they name public holidays (PH), but places.json names no "publicHolidays" list`))
	}
	x.hours = rules
	return x, nil
}

// rules picks the hours for ev: eventHours, else the place's, else the
// source's.
func (x *expander) rules(ev model.Event, eventHours string) []openinghours.Rule {
	if eventHours != "" {
		rules, err := openinghours.Parse(eventHours)
		if err == nil {
			return rules
		}
		x.log.Debug("opening hours of an event not usable", slog.String("source", x.cfg.Name), logging.Text("title", ev.Title), logging.Err(err))
	}
	if ev.Place == "" {
		ev.Place = x.cfg.Place
	}
	if rules := x.book.placeHours(ev); len(rules) > 0 {
		return rules
	}
	return x.hours
}

// window returns the days a range from first to last is split into: from
// today, to the source's daysAhead or else defaultICalWindowDays after the
// first of them, at most maxOccurrences. ok is false when the range has none,
// because it is over or has not begun within the window.
func (x *expander) window(first, last time.Time, clk model.Clock) (from, to time.Time, ok bool) {
	today, err := time.Parse("2006-01-02", clk.Today())
	if err != nil {
		return from, to, false
	}
	from = first
	if from.Before(today) {
		from = today
	}
	if x.cfg.DaysAhead > 0 {
		to = today.AddDate(0, 0, x.cfg.DaysAhead)
	} else {
		to = from.AddDate(0, 0, defaultICalWindowDays)
	}
	if last.Before(to) {
		to = last
	}
	if limit := from.AddDate(0, 0, maxOccurrences-1); limit.Before(to) {
		to = limit
	}
	return from, to, !to.Before(from)
}

// expand turns ev, which runs from ev.Date to lastDay (YYYY-MM-DD), into one
// event per day of the window. lastDay "" leaves ev as it is, as does a range
// outside the window: the common filters decide about its first day.
func (x *expander) expand(ev model.Event, lastDay, eventHours string, clk model.Clock) []model.Event {
	first, err1 := time.Parse("2006-01-02", ev.Date)
	last, err2 := time.Parse("2006-01-02", lastDay)
	if err1 != nil || err2 != nil || !last.After(first) {
		return []model.Event{ev}
	}
	from, to, ok := x.window(first, last, clk)
	if !ok {
		return []model.Event{ev}
	}
	// Stable ids "<id>|<day>"; a source without ids gets them from the
	// first day, title and venue, so that changed opening hours keep them.
	id := ev.Source.SourceID
	if id == "" {
		id = strings.Join([]string{ev.Date, ev.Title, ev.Location.Name}, "|")
	}
	return x.perDay(ev, dayRange{first: first, last: last, from: from, to: to}, id, x.rules(ev, eventHours))
}

// dayRange is a range of days and the part of it that becomes events.
type dayRange struct {
	first, last time.Time // of the whole event
	from, to    time.Time // inside the window, both included
}

// perDay makes the events of r: the opening days by rules, each with that
// day's hours, or without rules every day, the first keeping ev's times and
// the others all-day. A range without a single opening day does not match the
// hours and is taken as if there were none, so that no event disappears.
func (x *expander) perDay(ev model.Event, r dayRange, id string, rules []openinghours.Rule) []model.Event {
	if len(rules) > 0 && !x.opens(r, rules) {
		x.log.Debug("event on no opening day, its hours are not applied", slog.String("source", x.cfg.Name), logging.Text("title", ev.Title))
		rules = nil
	}
	firstDay := r.first.Format("2006-01-02")
	var out []model.Event
	for d := r.from; !d.After(r.to); d = d.AddDate(0, 0, 1) {
		e := ev
		e.Date = d.Format("2006-01-02")
		e.Source.SourceID = id + "|" + e.Date
		if len(rules) == 0 {
			if e.Date != firstDay {
				e.StartTime, e.EndTime = "", ""
			}
		} else {
			day := openinghours.On(rules, d, x.book.isHoliday(d))
			if day.Off {
				continue
			}
			e.StartTime, e.EndTime = dayTimes(day.Spans)
		}
		out = append(out, e)
	}
	return out
}

// opens reports whether rules open on a day of the whole range.
func (x *expander) opens(r dayRange, rules []openinghours.Rule) bool {
	d := r.first
	for i := 0; i < maxHoursSearch && !d.After(r.last); i++ {
		if !openinghours.On(rules, d, x.book.isHoliday(d)).Off {
			return true
		}
		d = d.AddDate(0, 0, 1)
	}
	return false
}

// dayTimes are the start and end of a day with the opening spans: the first
// opening and the last closing, "" and "" when the hours are unknown or the
// day is open around the clock.
func dayTimes(spans []openinghours.Span) (start, end string) {
	if len(spans) == 0 {
		return "", ""
	}
	from, to := spans[0].Start, spans[0].End
	for _, s := range spans[1:] {
		from, to = min(from, s.Start), max(to, s.End)
	}
	if from == 0 && to >= 24*60 {
		return "", ""
	}
	clock := func(m int) string { return fmt.Sprintf("%02d:%02d", m/60%24, m%60) }
	return clock(from), clock(to)
}
