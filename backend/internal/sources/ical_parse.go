package sources

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type icalProp struct {
	name   string
	params map[string]string
	value  string
}

type vevent struct {
	props map[string][]icalProp
}

func (v vevent) first(name string) (icalProp, bool) {
	p, ok := v.props[name]
	if !ok || len(p) == 0 {
		return icalProp{}, false
	}
	return p[0], true
}

func (v vevent) text(name string) string {
	p, ok := v.first(name)
	if !ok {
		return ""
	}
	return unescapeText(p.value)
}

// unfold joins RFC 5545 folded lines (CRLF followed by space or tab).
//
// Some exporters (e.g. TYPO3 tx_cal on kirche-mv.de) end content lines with
// CRLF but wrap long values with a bare LF and no folding space, and put the
// parts of a LOCATION on bare-LF + tab lines. When most line breaks are CRLF,
// a bare LF is taken as such a break inside the value: followed by a tab it
// becomes "\n" (kept as a part separator, see icalLocation), otherwise a
// space (the exporter drops the space it wraps at). A bare LF that is
// followed by a known property still starts a new line. Files with LF line
// endings only can't be told apart this way and are unfolded as before.
func unfold(s string) []string {
	if crlf := strings.Count(s, "\r\n"); crlf == 0 || crlf*2 <= strings.Count(s, "\n") {
		return unfoldStrict(s)
	}
	var lines []string
	prevBare := false
	for _, l := range strings.Split(s, "\n") {
		crlf := strings.HasSuffix(l, "\r")
		l = strings.TrimSuffix(l, "\r")
		switch {
		case l == "":
		case len(lines) == 0:
			lines = append(lines, l)
		case prevBare && !startsICalProperty(l):
			if strings.HasPrefix(l, "\t") {
				lines[len(lines)-1] += "\n" + l[1:]
			} else {
				lines[len(lines)-1] += " " + strings.TrimPrefix(l, " ")
			}
		case strings.HasPrefix(l, " ") || strings.HasPrefix(l, "\t"):
			lines[len(lines)-1] += l[1:]
		default:
			lines = append(lines, l)
		}
		prevBare = !crlf
	}
	return lines
}

func unfoldStrict(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	var lines []string
	for _, l := range strings.Split(s, "\n") {
		if (strings.HasPrefix(l, " ") || strings.HasPrefix(l, "\t")) && len(lines) > 0 {
			lines[len(lines)-1] += l[1:]
			continue
		}
		lines = append(lines, l)
	}
	return lines
}

// icalPropertyNames are the RFC 5545/7986 properties of VCALENDAR, VEVENT,
// VTIMEZONE and VALARM; startsICalProperty also accepts X- names.
var icalPropertyNames = map[string]bool{
	"BEGIN": true, "END": true, "VERSION": true, "PRODID": true, "CALSCALE": true, "METHOD": true,
	"UID": true, "DTSTAMP": true, "DTSTART": true, "DTEND": true, "DURATION": true, "SUMMARY": true,
	"DESCRIPTION": true, "LOCATION": true, "URL": true, "ORGANIZER": true, "ATTENDEE": true,
	"CATEGORIES": true, "CLASS": true, "STATUS": true, "TRANSP": true, "SEQUENCE": true,
	"CREATED": true, "LAST-MODIFIED": true, "RRULE": true, "RDATE": true, "EXDATE": true,
	"RECURRENCE-ID": true, "GEO": true, "PRIORITY": true, "RESOURCES": true, "CONTACT": true,
	"COMMENT": true, "ATTACH": true, "RELATED-TO": true, "REQUEST-STATUS": true, "TZID": true,
	"TZNAME": true, "TZOFFSETFROM": true, "TZOFFSETTO": true, "TZURL": true, "TRIGGER": true,
	"ACTION": true, "REPEAT": true, "IMAGE": true, "COLOR": true, "CONFERENCE": true, "REFRESH-INTERVAL": true,
}

func startsICalProperty(l string) bool {
	end := strings.IndexAny(l, ";:")
	if end <= 0 {
		return false
	}
	name := l[:end]
	if strings.HasPrefix(name, "X-") {
		return strings.Trim(name, "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-") == ""
	}
	return icalPropertyNames[name]
}

func parseLine(line string) (icalProp, bool) {
	// The value starts after the first ':' that is not inside a quoted
	// parameter value.
	inQuote := false
	colon := -1
	for i, r := range line {
		if r == '"' {
			inQuote = !inQuote
		} else if r == ':' && !inQuote {
			colon = i
			break
		}
	}
	if colon < 0 {
		return icalProp{}, false
	}
	head, value := line[:colon], line[colon+1:]
	parts := strings.Split(head, ";")
	p := icalProp{name: strings.ToUpper(parts[0]), params: map[string]string{}, value: value}
	for _, kv := range parts[1:] {
		if k, v, ok := strings.Cut(kv, "="); ok {
			p.params[strings.ToUpper(k)] = strings.Trim(v, `"`)
		}
	}
	return p, true
}

// unescapeText also turns \" into " - not an RFC 5545 escape, but written by
// some exporters (kirche-mv.de); valid files never contain it.
var textUnescaper = strings.NewReplacer(`\n`, "\n", `\N`, "\n", `\,`, ",", `\;`, ";", `\"`, `"`, `\\`, `\`)

func unescapeText(s string) string {
	return textUnescaper.Replace(s)
}

func parseCalendar(s string) (events []vevent, calTZ string) {
	var cur *vevent
	depth := 0 // nesting inside VEVENT (VALARM etc.)
	for _, line := range unfold(s) {
		if line == "" {
			continue
		}
		p, ok := parseLine(line)
		if !ok {
			continue
		}
		switch {
		case p.name == "BEGIN" && strings.EqualFold(p.value, "VEVENT"):
			cur = &vevent{props: map[string][]icalProp{}}
			depth = 0
		case p.name == "END" && strings.EqualFold(p.value, "VEVENT"):
			if cur != nil {
				events = append(events, *cur)
			}
			cur = nil
		case cur != nil && p.name == "BEGIN":
			depth++
		case cur != nil && p.name == "END":
			depth--
		case cur != nil && depth == 0:
			cur.props[p.name] = append(cur.props[p.name], p)
		case cur == nil && p.name == "X-WR-TIMEZONE":
			calTZ = strings.TrimSpace(p.value)
		}
	}
	return events, calTZ
}

// zoneCache holds the time zones loaded during one parse run, by name, so
// that each is unpacked only once. An unknown name is kept as nil. A nil
// zoneCache loads without keeping.
type zoneCache map[string]*time.Location

// load returns the time zone name, or nil when it is unknown.
func (c zoneCache) load(name string) *time.Location {
	if l, ok := c[name]; ok {
		return l
	}
	l, err := time.LoadLocation(name)
	if err != nil {
		l = nil
	}
	if c != nil {
		c[name] = l
	}
	return l
}

// parseICalTime returns the instant and whether it is a date-only value.
// A date or floating time without TZID or calTZ is in loc, the instance
// timezone.
func parseICalTime(p icalProp, calTZ string, loc *time.Location, zones zoneCache) (time.Time, bool, error) {
	v := strings.TrimSpace(p.value)
	if strings.EqualFold(p.params["VALUE"], "DATE") || len(v) == 8 {
		t, err := time.ParseInLocation("20060102", v, loc)
		return t, true, err
	}
	if strings.HasSuffix(v, "Z") {
		t, err := time.Parse("20060102T150405Z", v)
		return t, false, err
	}
	tz := p.params["TZID"]
	if tz == "" {
		tz = calTZ
	}
	if tz != "" {
		if l := zones.load(strings.TrimPrefix(tz, "/")); l != nil {
			loc = l
		}
		// Unknown zone names (e.g. Windows "W. Europe Standard Time"):
		// fall back to the instance timezone rather than failing.
	}
	t, err := time.ParseInLocation("20060102T150405", v, loc)
	return t, false, err
}

// parseDuration handles the common subset of RFC 5545 durations:
// P#W, P#DT#H#M#S (any part optional).
func parseDuration(s string) (time.Duration, bool) {
	s = strings.ToUpper(strings.TrimSpace(s))
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimLeft(s, "+-")
	if !strings.HasPrefix(s, "P") {
		return 0, false
	}
	s = s[1:]
	var d time.Duration
	inTime := false
	num := ""
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			num += string(r)
		case r == 'T':
			inTime = true
		default:
			n, err := strconv.Atoi(num)
			if err != nil {
				return 0, false
			}
			num = ""
			switch {
			case r == 'W':
				d += time.Duration(n) * 7 * 24 * time.Hour
			case r == 'D':
				d += time.Duration(n) * 24 * time.Hour
			case r == 'H' && inTime:
				d += time.Duration(n) * time.Hour
			case r == 'M' && inTime:
				d += time.Duration(n) * time.Minute
			case r == 'S' && inTime:
				d += time.Duration(n) * time.Second
			default:
				return 0, false
			}
		}
	}
	if neg {
		d = -d
	}
	return d, true
}

// parseUTCAs reads the "icalUTCAs" option: "local" or an offset such as
// "+01:00" / "+0100".
func parseUTCAs(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if strings.EqualFold(s, "local") {
		return 0, nil
	}
	m := utcOffsetRe.FindStringSubmatch(s)
	if m == nil {
		return 0, fmt.Errorf(`icalUTCAs %q: want "local" or an offset like "+01:00"`, s)
	}
	hours, _ := strconv.Atoi(m[2])
	mins, _ := strconv.Atoi(m[3])
	d := time.Duration(hours)*time.Hour + time.Duration(mins)*time.Minute
	if m[1] == "-" {
		d = -d
	}
	return d, nil
}

var utcOffsetRe = regexp.MustCompile(`^([+-])(\d{2}):?(\d{2})$`)

// shiftUTCTimes rewrites the UTC ("...Z") start, end and exception times of
// every event into floating local times shifted by `shift`: for exporters
// that mark local times as UTC after subtracting a fixed offset regardless
// of daylight saving time.
func shiftUTCTimes(vevents []vevent, shift time.Duration) {
	for _, v := range vevents {
		for _, name := range []string{"DTSTART", "DTEND", "RECURRENCE-ID", "EXDATE"} {
			ps := v.props[name]
			for i := range ps {
				vals := strings.Split(ps[i].value, ",")
				for j, val := range vals {
					if t, err := time.Parse("20060102T150405Z", strings.TrimSpace(val)); err == nil {
						vals[j] = t.Add(shift).Format("20060102T150405")
					}
				}
				ps[i].value = strings.Join(vals, ",")
			}
		}
	}
}
