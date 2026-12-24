package sources

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	// maxRRuleInterval is the largest INTERVAL accepted; more is no real
	// series and can overflow the date arithmetic.
	maxRRuleInterval = 1000
	// maxDailySteps and maxWeeklySteps bound the loop of one rule (50
	// years), whatever the window and the exceptions are.
	maxDailySteps  = 50 * 366
	maxWeeklySteps = 50 * 53
)

var weekdays = map[string]time.Weekday{
	"SU": time.Sunday, "MO": time.Monday, "TU": time.Tuesday, "WE": time.Wednesday,
	"TH": time.Thursday, "FR": time.Friday, "SA": time.Saturday,
}

// rruleWindow is the time range expandRRule returns occurrences for, and
// the instance timezone a floating UNTIL is in.
type rruleWindow struct {
	from time.Time
	to   time.Time
	loc  *time.Location
}

// expandRRule returns the occurrence starts of a recurring event from
// w.from on and before w.to. Occurrences before w.from are counted, so
// COUNT is honoured, but not returned and not held against
// maxOccurrences: a series that began years ago still shows its dates in
// the window. Unsupported rule parts make it fall back to the first
// occurrence only, with an error saying what is not supported. A floating
// UNTIL is in w.loc, the instance timezone.
func expandRRule(start time.Time, rule string, ex map[int64]bool, w rruleWindow) ([]time.Time, error) {
	parts := splitRRule(rule)
	if err := checkRRuleParts(parts, rule); err != nil {
		return []time.Time{start}, err
	}
	r, err := parseRRule(parts, w.to, w.loc)
	if err != nil {
		return []time.Time{start}, err
	}
	e := &rruleExpansion{rrule: r, start: start, from: w.from, ex: ex}
	switch r.freq {
	case "DAILY":
		e.daily()
	case "WEEKLY":
		e.weekly()
	case "MONTHLY":
		e.monthly()
	case "YEARLY":
		e.yearly()
	default:
		return []time.Time{start}, fmt.Errorf("RRULE FREQ %q not supported", r.freq)
	}
	return e.out, nil
}

// rrule is a parsed recurrence rule.
type rrule struct {
	freq     string
	interval int
	count    int       // -1: no COUNT
	until    time.Time // exclusive; the end of the window when earlier
	byDay    []time.Weekday
	// monthDays is BYDAY of a MONTHLY rule, byMonthDay its BYMONTHDAY.
	monthDays  []nthDay
	byMonthDay []int
}

// nthDay is the n-th such weekday of the month: n is 1..5 or -5..-1.
type nthDay struct {
	n  int
	wd time.Weekday
}

// splitRRule returns the parts of rule by upper-case name, values in upper
// case.
func splitRRule(rule string) map[string]string {
	parts := map[string]string{}
	for _, kv := range strings.Split(rule, ";") {
		if k, v, ok := strings.Cut(kv, "="); ok {
			parts[strings.ToUpper(k)] = strings.ToUpper(v)
		}
	}
	return parts
}

// checkRRuleParts reports the first rule part, or combination of parts,
// that expandRRule does not support.
func checkRRuleParts(parts map[string]string, rule string) error {
	freq := parts["FREQ"]
	for k := range parts {
		switch k {
		case "FREQ", "INTERVAL", "COUNT", "UNTIL", "WKST":
		case "BYDAY":
			if freq != "WEEKLY" && freq != "MONTHLY" {
				return fmt.Errorf("RRULE %q not supported (BYDAY only with WEEKLY or MONTHLY)", rule)
			}
			if freq == "MONTHLY" && parts["BYMONTHDAY"] != "" {
				return fmt.Errorf("RRULE %q not supported (BYDAY with BYMONTHDAY)", rule)
			}
		case "BYMONTHDAY":
			if freq != "MONTHLY" {
				return fmt.Errorf("RRULE %q not supported (BYMONTHDAY only with MONTHLY)", rule)
			}
		default:
			return fmt.Errorf("RRULE part %s not supported in %q", k, rule)
		}
	}
	return nil
}

// parseRRule reads the supported parts; UNTIL is cut to the end of the
// window to.
func parseRRule(parts map[string]string, to time.Time, loc *time.Location) (rrule, error) {
	r := rrule{freq: parts["FREQ"], interval: 1, count: -1, until: rruleUntil(parts["UNTIL"], to, loc)}
	// Out of range, Atoi returns the largest int, so that is refused too.
	n, convErr := strconv.Atoi(parts["INTERVAL"])
	if n > maxRRuleInterval {
		return r, fmt.Errorf("RRULE INTERVAL %s not supported (at most %d)", parts["INTERVAL"], maxRRuleInterval)
	}
	if convErr == nil && n > 0 {
		r.interval = n
	}
	if n, err := strconv.Atoi(parts["COUNT"]); err == nil && n > 0 {
		r.count = n
	}
	var err error
	switch {
	case r.freq == "MONTHLY":
		if r.monthDays, err = parseMonthlyByDay(parts["BYDAY"]); err != nil {
			return r, err
		}
		r.byMonthDay, err = parseByMonthDay(parts["BYMONTHDAY"])
	case r.freq == "WEEKLY" && parts["BYDAY"] != "":
		r.byDay, err = parseWeeklyByDay(parts["BYDAY"])
	}
	return r, err
}

// rruleUntil returns the exclusive end of the occurrences: UNTIL u, or to
// when u is empty, invalid or later.
func rruleUntil(u string, to time.Time, loc *time.Location) time.Time {
	if u == "" {
		return to
	}
	t, _, err := parseICalTime(icalProp{value: u, params: map[string]string{}}, "", loc, nil)
	if err != nil {
		return to
	}
	if len(u) == 8 {
		t = t.AddDate(0, 0, 1) // date-only UNTIL is inclusive
	} else {
		t = t.Add(time.Second)
	}
	if t.Before(to) {
		return t
	}
	return to
}

// parseMonthlyByDay reads BYDAY of a MONTHLY rule, such as 2SA,-1FR.
func parseMonthlyByDay(s string) ([]nthDay, error) {
	var out []nthDay
	for _, d := range strings.Split(s, ",") {
		if d == "" {
			continue
		}
		wd, ok := weekdays[strings.TrimLeft(d, "+-0123456789")]
		n, err := strconv.Atoi(strings.TrimRight(d, "ABCDEFGHIJKLMNOPQRSTUVWXYZ"))
		if !ok || err != nil || n == 0 || n > 5 || n < -5 {
			return nil, fmt.Errorf("RRULE BYDAY %q not supported in MONTHLY rule (needs an ordinal like 2SA or -1FR)", d)
		}
		out = append(out, nthDay{n, wd})
	}
	return out, nil
}

// parseByMonthDay reads BYMONTHDAY, such as 1,15,-1.
func parseByMonthDay(s string) ([]int, error) {
	var out []int
	for _, d := range strings.Split(s, ",") {
		if d == "" {
			continue
		}
		n, err := strconv.Atoi(d)
		if err != nil || n == 0 || n > 31 || n < -31 {
			return nil, fmt.Errorf("RRULE BYMONTHDAY %q not supported", d)
		}
		out = append(out, n)
	}
	return out, nil
}

// parseWeeklyByDay reads BYDAY of a WEEKLY rule, sorted Monday first.
func parseWeeklyByDay(s string) ([]time.Weekday, error) {
	var out []time.Weekday
	for _, d := range strings.Split(s, ",") {
		wd, ok := weekdays[strings.TrimLeft(d, "+-0123456789")]
		if !ok {
			return nil, fmt.Errorf("RRULE BYDAY %q not supported", d)
		}
		out = append(out, wd)
	}
	sort.Slice(out, func(i, j int) bool {
		return (out[i]+6)%7 < (out[j]+6)%7 // Monday first
	})
	return out, nil
}

// rruleExpansion collects the occurrences of one rule.
type rruleExpansion struct {
	rrule
	start time.Time
	from  time.Time
	ex    map[int64]bool
	out   []time.Time
	// emitted counts the occurrences from DTSTART on, for COUNT.
	emitted int
}

// add records the occurrence t and reports whether the expansion goes on.
func (e *rruleExpansion) add(t time.Time) bool {
	if !t.Before(e.until) || len(e.out) >= maxOccurrences || (e.count >= 0 && e.emitted >= e.count) {
		return false
	}
	if t.Before(e.start) {
		return true
	}
	e.emitted++
	if !t.Before(e.from) && !e.ex[t.Unix()] {
		e.out = append(e.out, t)
	}
	return true
}

// periodsBefore is the number of periods of stepDays days between
// DTSTART and the window that need no visit: a daily series from 1990
// would otherwise walk through every day since. One period less than
// fit, so a shift by daylight saving time cannot skip an occurrence.
func (e *rruleExpansion) periodsBefore(stepDays int) int {
	days := (e.from.Unix() - e.start.Unix()) / 86400
	if days <= 0 {
		return 0
	}
	return int(max(days/int64(stepDays)-1, 0))
}

func (e *rruleExpansion) daily() {
	first := e.periodsBefore(e.interval)
	e.emitted = first
	for i := first; i-first <= maxDailySteps; i++ {
		if !e.add(e.start.AddDate(0, 0, i*e.interval)) {
			return
		}
	}
}

func (e *rruleExpansion) weekly() {
	first := e.periodsBefore(7 * e.interval)
	if len(e.byDay) == 0 {
		e.emitted = first
		for i := first; i-first <= maxWeeklySteps; i++ {
			if !e.add(e.start.AddDate(0, 0, 7*i*e.interval)) {
				return
			}
		}
		return
	}
	// Start of the week (Monday) containing DTSTART.
	weekStart := e.start.AddDate(0, 0, -((int(e.start.Weekday()) + 6) % 7))
	if first > 0 {
		// The first week counts from DTSTART on, the skipped ones in full.
		for _, wd := range e.byDay {
			if !weekStart.AddDate(0, 0, (int(wd)+6)%7).Before(e.start) {
				e.emitted++
			}
		}
		e.emitted += (first - 1) * len(e.byDay)
	}
	for w := first; w-first <= maxWeeklySteps; w++ {
		base := weekStart.AddDate(0, 0, 7*w*e.interval)
		for _, wd := range e.byDay {
			if !e.add(base.AddDate(0, 0, (int(wd)+6)%7)) {
				return
			}
		}
	}
}

func (e *rruleExpansion) monthly() {
	if len(e.monthDays) > 0 || len(e.byMonthDay) > 0 {
		e.monthlyByDays()
		return
	}
	for i := 0; ; i++ {
		t := e.start.AddDate(0, i*e.interval, 0)
		if t.Day() != e.start.Day() {
			continue // e.g. the 31st in a 30-day month: skipped, like RFC 5545
		}
		if !e.add(t) || i > 12*50 {
			return
		}
	}
}

// monthlyByDays walks the months from DTSTART's month in steps of
// interval; the occurrences of a month are sorted, those before DTSTART
// are dropped by add. Months without the day (a 5th Saturday, the 31st)
// just yield fewer or no occurrences, like RFC 5545.
func (e *rruleExpansion) monthlyByDays() {
	s := e.start
	for i := 0; i <= 12*50; i++ {
		first := time.Date(s.Year(), s.Month()+time.Month(i*e.interval), 1,
			s.Hour(), s.Minute(), s.Second(), s.Nanosecond(), s.Location())
		if !first.Before(e.until) {
			return
		}
		days := e.daysOfMonth(first)
		for j, d := range days {
			if j > 0 && d == days[j-1] {
				continue
			}
			if !e.add(first.AddDate(0, 0, d-1)) {
				return
			}
		}
	}
}

// daysOfMonth returns the sorted days, with duplicates, of the month that
// starts at first which BYMONTHDAY and BYDAY select.
func (e *rruleExpansion) daysOfMonth(first time.Time) []int {
	dim := time.Date(first.Year(), first.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
	var days []int
	for _, d := range e.byMonthDay {
		if d < 0 {
			d += dim + 1
		}
		if d >= 1 && d <= dim {
			days = append(days, d)
		}
	}
	for _, nd := range e.monthDays {
		if d := nd.dayOfMonth(first.Weekday(), dim); d >= 1 && d <= dim {
			days = append(days, d)
		}
	}
	sort.Ints(days)
	return days
}

// dayOfMonth returns the day of nd in a month of dim days that starts on
// the weekday firstWD; outside 1..dim when the month has no such day.
func (nd nthDay) dayOfMonth(firstWD time.Weekday, dim int) int {
	if nd.n > 0 {
		lead := (int(nd.wd) - int(firstWD) + 7) % 7
		return 1 + lead + 7*(nd.n-1)
	}
	last := (int(firstWD) + dim - 1) % 7
	return dim - (last-int(nd.wd)+7)%7 + 7*(nd.n+1)
}

func (e *rruleExpansion) yearly() {
	for i := 0; ; i++ {
		if !e.add(e.start.AddDate(i*e.interval, 0, 0)) || i > 200 {
			return
		}
	}
}
