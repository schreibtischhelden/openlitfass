package sources

import (
	"log"
	"sort"
	"strconv"
	"strings"
	"time"
)

var weekdays = map[string]time.Weekday{
	"SU": time.Sunday, "MO": time.Monday, "TU": time.Tuesday, "WE": time.Wednesday,
	"TH": time.Thursday, "FR": time.Friday, "SA": time.Saturday,
}

// expandRRule returns the occurrence starts of a recurring event from
// `from` on and before `to`. Occurrences before `from` are counted, so
// COUNT is honoured, but not returned and not held against
// maxOccurrences: a series that began years ago still shows its dates in
// the window. Unsupported rule parts make it fall back to the first
// occurrence only, with a log line. A floating UNTIL is in loc, the
// instance timezone.
func expandRRule(start time.Time, rule string, ex map[int64]bool, from, to time.Time, loc *time.Location) []time.Time {
	parts := map[string]string{}
	for _, kv := range strings.Split(rule, ";") {
		if k, v, ok := strings.Cut(kv, "="); ok {
			parts[strings.ToUpper(k)] = strings.ToUpper(v)
		}
	}
	freq := parts["FREQ"]
	interval := 1
	if n, err := strconv.Atoi(parts["INTERVAL"]); err == nil && n > 0 {
		interval = n
	}
	count := -1
	if n, err := strconv.Atoi(parts["COUNT"]); err == nil && n > 0 {
		count = n
	}
	until := to
	if u := parts["UNTIL"]; u != "" {
		if t, _, err := parseICalTime(icalProp{value: u, params: map[string]string{}}, "", loc); err == nil {
			if len(u) == 8 {
				t = t.AddDate(0, 0, 1) // date-only UNTIL is inclusive
			} else {
				t = t.Add(time.Second)
			}
			if t.Before(until) {
				until = t
			}
		}
	}
	for k := range parts {
		switch k {
		case "FREQ", "INTERVAL", "COUNT", "UNTIL", "WKST":
		case "BYDAY":
			if freq != "WEEKLY" && freq != "MONTHLY" {
				log.Printf("ical: RRULE %q not supported (BYDAY only with WEEKLY or MONTHLY), using first occurrence only", rule)
				return []time.Time{start}
			}
			if freq == "MONTHLY" && parts["BYMONTHDAY"] != "" {
				log.Printf("ical: RRULE %q not supported (BYDAY with BYMONTHDAY), using first occurrence only", rule)
				return []time.Time{start}
			}
		case "BYMONTHDAY":
			if freq != "MONTHLY" {
				log.Printf("ical: RRULE %q not supported (BYMONTHDAY only with MONTHLY), using first occurrence only", rule)
				return []time.Time{start}
			}
		default:
			log.Printf("ical: RRULE part %s not supported in %q, using first occurrence only", k, rule)
			return []time.Time{start}
		}
	}

	var byDay []time.Weekday
	type nthDay struct {
		n  int // 1..5 or -5..-1: the n-th such weekday of the month
		wd time.Weekday
	}
	var monthDays []nthDay // MONTHLY BYDAY
	var byMonthDay []int   // MONTHLY BYMONTHDAY
	if freq == "MONTHLY" {
		for _, d := range strings.Split(parts["BYDAY"], ",") {
			if d == "" {
				continue
			}
			wd, ok := weekdays[strings.TrimLeft(d, "+-0123456789")]
			n, err := strconv.Atoi(strings.TrimRight(d, "ABCDEFGHIJKLMNOPQRSTUVWXYZ"))
			if !ok || err != nil || n == 0 || n > 5 || n < -5 {
				log.Printf("ical: RRULE BYDAY %q not supported in MONTHLY rule (needs an ordinal like 2SA or -1FR), using first occurrence only", d)
				return []time.Time{start}
			}
			monthDays = append(monthDays, nthDay{n, wd})
		}
		for _, d := range strings.Split(parts["BYMONTHDAY"], ",") {
			if d == "" {
				continue
			}
			n, err := strconv.Atoi(d)
			if err != nil || n == 0 || n > 31 || n < -31 {
				log.Printf("ical: RRULE BYMONTHDAY %q not supported, using first occurrence only", d)
				return []time.Time{start}
			}
			byMonthDay = append(byMonthDay, n)
		}
	}
	if freq == "WEEKLY" && parts["BYDAY"] != "" {
		for _, d := range strings.Split(parts["BYDAY"], ",") {
			wd, ok := weekdays[strings.TrimLeft(d, "+-0123456789")]
			if !ok {
				log.Printf("ical: RRULE BYDAY %q not supported, using first occurrence only", d)
				return []time.Time{start}
			}
			byDay = append(byDay, wd)
		}
		sort.Slice(byDay, func(i, j int) bool {
			return (byDay[i]+6)%7 < (byDay[j]+6)%7 // Monday first
		})
	}

	var out []time.Time
	emitted := 0 // occurrences from DTSTART on, for COUNT
	add := func(t time.Time) bool {
		if !t.Before(until) || len(out) >= maxOccurrences || (count >= 0 && emitted >= count) {
			return false
		}
		if t.Before(start) {
			return true
		}
		emitted++
		if !t.Before(from) && !ex[t.Unix()] {
			out = append(out, t)
		}
		return true
	}
	// periodsBefore is the number of periods of stepDays days between
	// DTSTART and the window that need no visit: a daily series from 1990
	// would otherwise walk through every day since. One period less than
	// fit, so a shift by daylight saving time cannot skip an occurrence.
	periodsBefore := func(stepDays int) int {
		days := (from.Unix() - start.Unix()) / 86400
		if days <= 0 {
			return 0
		}
		return int(max(days/int64(stepDays)-1, 0))
	}

	switch freq {
	case "DAILY":
		first := periodsBefore(interval)
		emitted = first
		for i := first; ; i++ {
			if !add(start.AddDate(0, 0, i*interval)) {
				break
			}
		}
	case "WEEKLY":
		first := periodsBefore(7 * interval)
		if len(byDay) == 0 {
			emitted = first
			for i := first; ; i++ {
				if !add(start.AddDate(0, 0, 7*i*interval)) {
					break
				}
			}
			break
		}
		// Start of the week (Monday) containing DTSTART.
		weekStart := start.AddDate(0, 0, -((int(start.Weekday()) + 6) % 7))
		if first > 0 {
			// The first week counts from DTSTART on, the skipped ones in full.
			for _, wd := range byDay {
				if !weekStart.AddDate(0, 0, (int(wd)+6)%7).Before(start) {
					emitted++
				}
			}
			emitted += (first - 1) * len(byDay)
		}
	weeks:
		for w := first; ; w++ {
			base := weekStart.AddDate(0, 0, 7*w*interval)
			for _, wd := range byDay {
				t := base.AddDate(0, 0, (int(wd)+6)%7)
				if !add(t) {
					break weeks
				}
			}
		}
	case "MONTHLY":
		if len(monthDays) > 0 || len(byMonthDay) > 0 {
			// Walk the months from DTSTART's month in steps of interval; the
			// occurrences of a month are sorted, those before DTSTART are
			// dropped by add. Months without the day (a 5th Saturday, the
			// 31st) just yield fewer or no occurrences, like RFC 5545.
		months:
			for i := 0; i <= 12*50; i++ {
				first := time.Date(start.Year(), start.Month()+time.Month(i*interval), 1,
					start.Hour(), start.Minute(), start.Second(), start.Nanosecond(), start.Location())
				if !first.Before(until) {
					break
				}
				dim := time.Date(first.Year(), first.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
				var days []int
				for _, d := range byMonthDay {
					if d < 0 {
						d += dim + 1
					}
					if d >= 1 && d <= dim {
						days = append(days, d)
					}
				}
				for _, nd := range monthDays {
					var d int
					if nd.n > 0 {
						lead := (int(nd.wd) - int(first.Weekday()) + 7) % 7
						d = 1 + lead + 7*(nd.n-1)
					} else {
						last := (int(first.Weekday()) + dim - 1) % 7
						d = dim - (last-int(nd.wd)+7)%7 + 7*(nd.n+1)
					}
					if d >= 1 && d <= dim {
						days = append(days, d)
					}
				}
				sort.Ints(days)
				for j, d := range days {
					if j > 0 && d == days[j-1] {
						continue
					}
					if !add(first.AddDate(0, 0, d-1)) {
						break months
					}
				}
			}
			break
		}
		for i := 0; ; i++ {
			t := start.AddDate(0, i*interval, 0)
			if t.Day() != start.Day() {
				continue // e.g. the 31st in a 30-day month: skipped, like RFC 5545
			}
			if !add(t) {
				break
			}
			if i > 12*50 {
				break
			}
		}
	case "YEARLY":
		for i := 0; ; i++ {
			if !add(start.AddDate(i*interval, 0, 0)) {
				break
			}
			if i > 200 {
				break
			}
		}
	default:
		log.Printf("ical: RRULE FREQ %q not supported, using first occurrence only", freq)
		return []time.Time{start}
	}
	return out
}
