package mapping

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/textclean"
)

// Date ranges as sites write them: "5. Dezember 2026 – 15. Januar 2027",
// "05.12. – 15.01.2027", "5.–8. Dezember 2026", "2026-12-05/2027-01-15",
// "vom 5. bis zum 8. Mai". These are words to parse a source with, not
// interface text.
const (
	isoDate = `(\d{4})-(\d{2})-(\d{2})`
	// numericDate needs the dot after the month, so that "10.00 - 18.00"
	// is not read as two dates.
	numericDate = `(\d{1,2})\.\s?(\d{1,2})\.((?:\s?\d{4}|\d{2})\b)?`
	namedDate   = `(\d{1,2})\.?\s?(januar|jänner|jan|februar|feb|märz|maerz|mär|mrz|april|apr|mai|juni|jun|juli|jul|august|aug|september|sept|sep|oktober|okt|november|nov|dezember|dez)\b\.?(?:\s?(\d{4})\b)?`
	// bareDay is the start of "5.–8. Dezember".
	bareDay = `(\d{1,2})\.`
	// between two dates: an optional time, the separator and an optional
	// weekday.
	rangeSep = `(?:,?\s*(?:um\s+)?\d{1,2}[:.]\d{2}(?:\s*Uhr)?)?\s*(?:–|—|-|/|\bbis(?:\s+zum)?\b|\bto\b)\s*(?:(?:montag|dienstag|mittwoch|donnerstag|freitag|samstag|sonnabend|sonntag|mo|di|mi|do|fr|sa|so)\b\.?,?\s*)?`
)

var (
	fullDate = `(?:` + isoDate + `|` + numericDate + `|` + namedDate + `)`
	// Groups: start 1-9 (ISO, numeric, named), 10 bare day, end 11-19.
	rangeRe  = regexp.MustCompile(`(?i)\b(?:` + isoDate + `|` + numericDate + `|` + namedDate + `|` + bareDay + `)` + rangeSep + fullDate)
	singleRe = regexp.MustCompile(`(?i)\b` + fullDate)
)

// monthNumbers maps the keys of germanMonths to 1-12.
func monthNumber(name string) int {
	t, err := time.Parse("Jan", germanMonths[strings.ToLower(name)])
	if err != nil {
		return 0
	}
	return int(t.Month())
}

// partialDate is a date as written: month and year are 0 when missing.
type partialDate struct{ day, month, year int }

// readDate reads the nine groups of fullDate.
func readDate(g []string) partialDate {
	n := func(s string) int { v, _ := strconv.Atoi(s); return v }
	switch {
	case g[0] != "":
		return partialDate{n(g[2]), n(g[1]), n(g[0])}
	case g[3] != "":
		y := n(strings.TrimSpace(g[5]))
		if len(strings.TrimSpace(g[5])) == 2 {
			y += 2000
		}
		return partialDate{n(g[3]), n(g[4]), y}
	}
	return partialDate{n(g[6]), monthNumber(g[7]), n(g[8])}
}

// date returns p as a day in year, ok false for a day that does not exist.
func (p partialDate) date(year int) (time.Time, bool) {
	d := time.Date(year, time.Month(p.month), p.day, 0, 0, 0, 0, time.UTC)
	return d, p.month >= 1 && p.month <= 12 && d.Day() == p.day && d.Month() == time.Month(p.month)
}

// ParseDateRange finds the first date range in s, or else the first single
// date, and returns its first and last day (YYYY-MM-DD; equal for a single
// date). A missing month or year of the start comes from the end; a range
// without any year is completed from clk like other dates without one.
func ParseDateRange(s string, clk model.Clock) (first, last string, ok bool) {
	s = textclean.CleanText(s)
	var start, end partialDate
	if g := rangeRe.FindStringSubmatch(s); g != nil {
		if g[10] != "" {
			start.day, _ = strconv.Atoi(g[10])
		} else {
			start = readDate(g[1:10])
		}
		end = readDate(g[11:20])
	} else if g := singleRe.FindStringSubmatch(s); g != nil {
		start = readDate(g[1:10])
		end = start
	} else {
		return "", "", false
	}
	if start.month == 0 {
		start.month = end.month
	}

	if end.year == 0 {
		end.year = start.year
		if end.year == 0 {
			d, valid := end.date(2000) // a leap year, so 29 February counts
			if !valid {
				return "", "", false
			}
			end.year = inferYear(d, clk.LocalNow()).Year()
		} else if before(end, start) {
			end.year++
		}
	}
	if start.year == 0 {
		start.year = end.year
		if before(end, start) {
			start.year--
		}
	}
	from, ok1 := start.date(start.year)
	to, ok2 := end.date(end.year)
	if !ok1 {
		return "", "", false
	}
	// A reversed or impossible end leaves the start alone.
	if !ok2 || to.Before(from) {
		to = from
	}
	return from.Format("2006-01-02"), to.Format("2006-01-02"), true
}

// before reports whether a comes earlier in the calendar year than b.
func before(a, b partialDate) bool {
	return a.month*100+a.day < b.month*100+b.day
}

// LastDay returns the last day of an event of m that runs over several days,
// or "" for an event on one day. ev is what BuildEvent made of item. The last
// day comes from dateRange, else endDate, else an end (with format) on a
// later day; a timed event shorter than 24 hours (a party past midnight)
// stays on its first day.
func (m *Rules) LastDay(item interface{}, ev model.Event, clk model.Clock) string {
	if _, err := time.Parse("2006-01-02", ev.Date); err != nil {
		return ""
	}
	later := func(last string) string {
		if last > ev.Date {
			return last
		}
		return ""
	}
	if s := m.DateRange.resolveString(item); s != "" {
		if _, last, ok := ParseDateRange(s, clk); ok && last > ev.Date {
			return last
		}
	}
	if m.EndDate.Format != "" {
		if end, _, ok := m.EndDate.resolveTimeClock(item, clk); ok {
			date, _ := clk.LocalParts(end)
			return later(date)
		}
	} else if s := m.EndDate.resolveString(item); s != "" {
		if first, _, ok := ParseDateRange(s, clk); ok {
			return later(first)
		}
	}
	start, startClock, ok := m.Start.resolveTimeClock(item, clk)
	if !ok {
		return ""
	}
	end, endClock, ok := m.End.resolveTimeClock(item, clk)
	if !ok || !end.After(start) {
		return ""
	}
	if startClock && endClock {
		if end.Sub(start) < 24*time.Hour {
			return ""
		}
		end = end.Add(-time.Nanosecond) // an end at midnight belongs to the day before
	}
	date, _ := clk.LocalParts(end)
	return later(date)
}

// EventHours returns the opening hours the item itself names (mapping
// "hours", OpenStreetMap opening_hours syntax), or "".
func (m *Rules) EventHours(item interface{}) string {
	return strings.TrimSpace(textclean.CleanText(m.Hours.resolveString(item)))
}
