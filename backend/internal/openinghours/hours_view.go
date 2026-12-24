package openinghours

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"openlitfass/backend/internal/i18n"
)

// Period is one block of the opening hours as shown on a place page:
// the week of a season (or of the whole year) or one exception. The texts
// come from the catalogue passed to View.
type Period struct {
	// Title names the dates ("April–September", "24.–26. Dezember"); empty
	// for the whole year.
	Title string `json:"title,omitempty"`
	// Dates are the dates the period covers, for marking the current one.
	Dates []DateRange `json:"dates,omitempty"`
	Rows  []Row       `json:"rows"`
}

// Row is one line: days ("Mo–Fr", "Feiertage"; empty when the period
// has no weekdays) and their hours ("9:00–17:30 Uhr", "geschlossen").
type Row struct {
	Days  string `json:"days,omitempty"`
	Times string `json:"times"`
}

// dayState is the outcome of the rules for one kind of day.
type dayState struct {
	set     bool
	times   []Span
	off     bool
	unknown bool
	comment string
}

func (s *dayState) apply(r Rule) {
	if r.Additional && s.set && !s.off && !s.unknown {
		if r.Off || r.Unknown {
			return
		}
		s.times = append(s.times, ruleTimes(r)...)
		return
	}
	*s = dayState{set: true, times: ruleTimes(r), off: r.Off, unknown: r.Unknown, comment: r.Comment}
}

func ruleTimes(r Rule) []Span {
	if r.Off || r.Unknown {
		return nil
	}
	if len(r.Times) == 0 {
		return []Span{{0, 1440}}
	}
	return r.Times
}

func (s dayState) text(texts *i18n.Catalogue) string {
	var t string
	switch {
	case !s.set || s.off:
		t = texts.T("backend.hours.closed")
	case s.unknown:
		if s.comment != "" {
			return s.comment
		}
		return texts.T("backend.hours.unknown")
	case len(s.times) == 1 && s.times[0] == Span{0, 1440}:
		t = texts.T("backend.hours.allDay")
	default:
		parts := make([]string, len(s.times))
		for i, sp := range s.times {
			parts[i] = clock(sp.Start) + "–" + clock(sp.End%1440)
			if sp.End == 1440 {
				parts[i] = clock(sp.Start) + "–24:00"
			}
		}
		t = texts.T("backend.hours.times", "times", strings.Join(parts, ", "))
	}
	if s.comment != "" {
		t += " (" + s.comment + ")"
	}
	return t
}

func clock(m int) string {
	return fmt.Sprintf("%d:%02d", m/60, m%60)
}

func matchesDay(r Rule, d int) bool {
	if len(r.Days) == 0 {
		return !r.PH
	}
	for _, x := range r.Days {
		if x == d {
			return true
		}
	}
	return false
}

func sameDates(a, b []DateRange) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// View arranges the rules for display: one week per season (rules
// with dates and weekdays, together with the rules for the whole year),
// one line per exception (rules with dates but no weekdays) and, without
// seasons, the week for the whole year. It approximates the rules for a
// reader; the exact evaluation ("open now") happens in the frontend.
//
//nolint:gocognit // accepted: over the size or complexity limit, split when next changed
func View(rules []Rule, texts *i18n.Catalogue) []Period {
	type group struct {
		dates  []DateRange
		rules  []Rule
		weekly bool
	}
	var base []Rule
	var groups []*group
	for _, r := range rules {
		if len(r.Dates) == 0 {
			base = append(base, r)
			continue
		}
		var g *group
		for _, x := range groups {
			if sameDates(x.dates, r.Dates) {
				g = x
			}
		}
		if g == nil {
			g = &group{dates: r.Dates}
			groups = append(groups, g)
		}
		g.rules = append(g.rules, r)
		if len(r.Days) > 0 || r.PH {
			g.weekly = true
		}
	}
	seasons := false
	for _, g := range groups {
		seasons = seasons || g.weekly
	}

	var out []Period
	if !seasons && len(base) > 0 {
		out = append(out, Period{Rows: week(base, texts)})
	}
	for _, g := range groups {
		if !g.weekly {
			var s dayState
			for _, r := range g.rules {
				s.apply(r)
			}
			out = append(out, Period{Title: datesTitle(g.dates, texts), Dates: g.dates, Rows: []Row{{Times: s.text(texts)}}})
			continue
		}
		var rs []Rule
		for _, r := range rules {
			if len(r.Dates) == 0 || sameDates(r.Dates, g.dates) {
				rs = append(rs, r)
			}
		}
		out = append(out, Period{Title: datesTitle(g.dates, texts), Dates: g.dates, Rows: week(rs, texts)})
	}
	return out
}

// week returns the rows for Monday to Sunday, consecutive days with the
// same hours on one row, and a row for public holidays if a rule names them.
//
//nolint:gocognit // accepted: over the size or complexity limit, split when next changed
//revive:disable:max-control-nesting accepted: nested too deeply, reduced when next changed
func week(rules []Rule, texts *i18n.Catalogue) []Row {
	var times [7]string
	allUnknown := true
	for d := 0; d < 7; d++ {
		var s dayState
		for _, r := range rules {
			if matchesDay(r, d) {
				s.apply(r)
			}
		}
		times[d] = s.text(texts)
		allUnknown = allUnknown && s.set && s.unknown
	}
	var rows []Row
	if times == [7]string{times[0], times[0], times[0], times[0], times[0], times[0], times[0]} {
		days := texts.T("backend.hours.daily")
		if allUnknown {
			days = ""
		}
		rows = append(rows, Row{Days: days, Times: times[0]})
	} else {
		for d := 0; d < 7; {
			e := d
			for e+1 < 7 && times[e+1] == times[d] {
				e++
			}
			days := dayShort(d, texts)
			if e == d+1 {
				days += ", " + dayShort(e, texts)
			} else if e > d {
				days += "–" + dayShort(e, texts)
			}
			rows = append(rows, Row{Days: days, Times: times[d]})
			d = e + 1
		}
	}
	if HasPH(rules) {
		var s dayState
		for _, r := range rules {
			if r.PH {
				s.apply(r)
			}
		}
		rows = append(rows, Row{Days: texts.T("backend.hours.holidays"), Times: s.text(texts)})
	}
	return rows
}

//revive:enable:max-control-nesting

// dayShort names a weekday of a Rule, 0 = Monday.
func dayShort(day int, texts *i18n.Catalogue) string {
	return texts.WeekdayShort(time.Weekday((day + 1) % 7))
}

func datesTitle(dates []DateRange, texts *i18n.Catalogue) string {
	parts := make([]string, len(dates))
	for i, d := range dates {
		parts[i] = dateRangeTitle(d, texts)
	}
	return strings.Join(parts, ", ")
}

func dateRangeTitle(d DateRange, texts *i18n.Catalogue) string {
	m1, d1, m2, d2 := d.From/100, d.From%100, d.To/100, d.To%100
	month := func(m int) string { return texts.Month(time.Month(m)) }
	dayAndMonth := func(day, m int) string {
		return texts.T("backend.date.dayAndMonth", "day", day, "month", month(m))
	}
	var t string
	wholeMonths := d1 == 1 && (d2 == monthDays[m2] || (m2 == 2 && d2 == 28))
	switch {
	case wholeMonths && m1 == m2:
		t = month(m1)
	case wholeMonths:
		t = month(m1) + "–" + month(m2)
	case d.From == d.To:
		t = dayAndMonth(d1, m1)
	case m1 == m2 && d2 > d1:
		t = texts.T("backend.date.daysOfMonth", "from", d1, "to", d2, "month", month(m1))
	case d.Year != 0 && d.To < d.From:
		return fmt.Sprintf("%s %d – %s %d", dayAndMonth(d1, m1), d.Year, dayAndMonth(d2, m2), d.Year+1)
	default:
		t = dayAndMonth(d1, m1) + " – " + dayAndMonth(d2, m2)
	}
	if d.Year != 0 {
		t += " " + strconv.Itoa(d.Year)
	}
	return t
}
