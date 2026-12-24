package openinghours

import "time"

// Day is what the rules say about one date.
type Day struct {
	// Spans are the opening spans, empty when Off or Unknown.
	Spans []Span
	// Off: closed, also when no rule applies to the date.
	Off bool
	// Unknown: the hours of the date are not known.
	Unknown bool
}

// On evaluates rules for date; holiday says whether date is a public
// holiday. As in the front end (web/js/lib/hours.js) the last matching rule
// wins, an additional one adds to it, and a date no rule applies to is
// closed.
func On(rules []Rule, date time.Time, holiday bool) Day {
	var day Day
	matched := false
	for _, r := range rules {
		if !r.appliesOn(date, holiday) {
			continue
		}
		var spans []Span
		if !r.Off && !r.Unknown {
			spans = r.Times
			if len(spans) == 0 {
				spans = []Span{{Start: 0, End: minutesPerDay}}
			}
		}
		if r.Additional && matched && !day.Off && !day.Unknown {
			day.Spans = append(day.Spans, spans...)
			continue
		}
		matched = true
		// Copy, so that appending never writes into the rule.
		day = Day{Spans: append([]Span(nil), spans...), Off: r.Off, Unknown: r.Unknown}
	}
	if !matched {
		day.Off = true
	}
	return day
}

const minutesPerDay = 24 * 60

func (r Rule) appliesOn(date time.Time, holiday bool) bool {
	if len(r.Dates) > 0 && !inDateRanges(r.Dates, date) {
		return false
	}
	if r.PH && holiday {
		return true
	}
	if len(r.Days) > 0 {
		weekday := (int(date.Weekday()) + 6) % 7 // 0 = Monday
		for _, d := range r.Days {
			if d == weekday {
				return true
			}
		}
		return false
	}
	return !r.PH
}

func inDateRanges(ranges []DateRange, date time.Time) bool {
	md := int(date.Month())*100 + date.Day()
	y := date.Year()
	for _, r := range ranges {
		wraps := r.From > r.To // past the turn of the year
		var in bool
		switch {
		case r.Year == 0 && wraps:
			in = md >= r.From || md <= r.To
		case r.Year == 0:
			in = md >= r.From && md <= r.To
		case wraps:
			in = (y == r.Year && md >= r.From) || (y == r.Year+1 && md <= r.To)
		default:
			in = y == r.Year && md >= r.From && md <= r.To
		}
		if in {
			return true
		}
	}
	return false
}
