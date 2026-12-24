package openinghours

import (
	"fmt"
	"strings"
)

// Period is one block of the opening hours as shown on a place page:
// the week of a season (or of the whole year) or one exception. The texts
// are German like the rest of the calendar.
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

var (
	dayShort  = [7]string{"Mo", "Di", "Mi", "Do", "Fr", "Sa", "So"}
	monthLong = [13]string{"", "Januar", "Februar", "März", "April", "Mai", "Juni", "Juli",
		"August", "September", "Oktober", "November", "Dezember"}
)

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

func (s dayState) text() string {
	var t string
	switch {
	case !s.set || s.off:
		t = "geschlossen"
	case s.unknown:
		if s.comment != "" {
			return s.comment
		}
		return "unbekannt"
	case len(s.times) == 1 && s.times[0] == Span{0, 1440}:
		t = "ganztägig geöffnet"
	default:
		parts := make([]string, len(s.times))
		for i, sp := range s.times {
			parts[i] = clock(sp.Start) + "–" + clock(sp.End%1440)
			if sp.End == 1440 {
				parts[i] = clock(sp.Start) + "–24:00"
			}
		}
		t = strings.Join(parts, ", ") + " Uhr"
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
func View(rules []Rule) []Period {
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
		out = append(out, Period{Rows: week(base)})
	}
	for _, g := range groups {
		if !g.weekly {
			var s dayState
			for _, r := range g.rules {
				s.apply(r)
			}
			out = append(out, Period{Title: datesTitle(g.dates), Dates: g.dates, Rows: []Row{{Times: s.text()}}})
			continue
		}
		var rs []Rule
		for _, r := range rules {
			if len(r.Dates) == 0 || sameDates(r.Dates, g.dates) {
				rs = append(rs, r)
			}
		}
		out = append(out, Period{Title: datesTitle(g.dates), Dates: g.dates, Rows: week(rs)})
	}
	return out
}

// week returns the rows for Monday to Sunday, consecutive days with the
// same hours on one row, and a row for public holidays if a rule names them.
//
//nolint:gocognit // accepted: over the size or complexity limit, split when next changed
//revive:disable:max-control-nesting accepted: nested too deeply, reduced when next changed
func week(rules []Rule) []Row {
	var texts [7]string
	allUnknown := true
	for d := 0; d < 7; d++ {
		var s dayState
		for _, r := range rules {
			if matchesDay(r, d) {
				s.apply(r)
			}
		}
		texts[d] = s.text()
		allUnknown = allUnknown && s.set && s.unknown
	}
	var rows []Row
	if texts == [7]string{texts[0], texts[0], texts[0], texts[0], texts[0], texts[0], texts[0]} {
		days := "täglich"
		if allUnknown {
			days = ""
		}
		rows = append(rows, Row{Days: days, Times: texts[0]})
	} else {
		for d := 0; d < 7; {
			e := d
			for e+1 < 7 && texts[e+1] == texts[d] {
				e++
			}
			days := dayShort[d]
			if e == d+1 {
				days += ", " + dayShort[e]
			} else if e > d {
				days += "–" + dayShort[e]
			}
			rows = append(rows, Row{Days: days, Times: texts[d]})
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
		rows = append(rows, Row{Days: "Feiertage", Times: s.text()})
	}
	return rows
}

//revive:enable:max-control-nesting

func datesTitle(dates []DateRange) string {
	parts := make([]string, len(dates))
	for i, d := range dates {
		parts[i] = dateRangeTitle(d)
	}
	return strings.Join(parts, ", ")
}

func dateRangeTitle(d DateRange) string {
	m1, d1, m2, d2 := d.From/100, d.From%100, d.To/100, d.To%100
	var t string
	wholeMonths := d1 == 1 && (d2 == monthDays[m2] || (m2 == 2 && d2 == 28))
	switch {
	case wholeMonths && m1 == m2:
		t = monthLong[m1]
	case wholeMonths:
		t = monthLong[m1] + "–" + monthLong[m2]
	case d.From == d.To:
		t = fmt.Sprintf("%d. %s", d1, monthLong[m1])
	case m1 == m2 && d2 > d1:
		t = fmt.Sprintf("%d.–%d. %s", d1, d2, monthLong[m1])
	case d.Year != 0 && d.To < d.From:
		return fmt.Sprintf("%d. %s %d – %d. %s %d", d1, monthLong[m1], d.Year, d2, monthLong[m2], d.Year+1)
	default:
		t = fmt.Sprintf("%d. %s – %d. %s", d1, monthLong[m1], d2, monthLong[m2])
	}
	if d.Year != 0 {
		t += fmt.Sprintf(" %d", d.Year)
	}
	return t
}
