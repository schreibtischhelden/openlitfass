package sources

import (
	"context"
	"fmt"
	"log"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/textclean"
)

// ICalSource reads an iCalendar (.ics, RFC 5545) feed - the export format
// of Google/Nextcloud/Outlook calendars and of most WordPress event plugins
// (Events Manager, The Events Calendar, MEC, ...).
//
// Supported: folded lines, text escapes, DTSTART/DTEND/DURATION as UTC,
// TZID or floating time (calendar X-WR-TIMEZONE, else the instance
// timezone), all-day events (VALUE=DATE), STATUS:CANCELLED (kept, flagged
// as model.Event.Cancelled - also for a cancelled RECURRENCE-ID occurrence),
// recurring events (RRULE: DAILY/WEEKLY/MONTHLY/YEARLY with INTERVAL,
// COUNT, UNTIL, BYDAY for WEEKLY, BYDAY with an ordinal (2SA, -1FR) and
// BYMONTHDAY for MONTHLY; EXDATE; RECURRENCE-ID overrides),
// expanded only inside the fetch window, multi-day events (one event per
// day while they run, see splitDays). Lenient with known exporter bugs:
// bare-LF line wraps in CRLF files, \" escapes, ORGANIZER names without CN,
// and (opt-in, "icalUTCAs") local times marked as UTC.
//
// Field mapping is fixed (no "mapping" block): SUMMARY -> title,
// DESCRIPTION -> description, URL, first CATEGORIES value -> category
// (translate with categoryMap), ORGANIZER;CN or a plain-name ORGANIZER ->
// organizer (else the config's "organizer"), X-APPLE-STRUCTURED-LOCATION
// title/address or LOCATION -> location (else "locationDefault"). iCal has
// no price field, so the price is unknown (nothing shown).
type ICalSource struct {
	cfg config.SourceConfig
}

func NewICalSource(cfg config.SourceConfig) *ICalSource {
	return &ICalSource{cfg: cfg}
}

func (s *ICalSource) Name() string { return s.cfg.Name }

// defaultICalWindowDays bounds RRULE expansion when the source sets no
// daysAhead; maxOccurrences bounds the occurrences of one event inside the
// window in any case.
const (
	defaultICalWindowDays = 180
	maxOccurrences        = 500
)

func (s *ICalSource) Fetch(ctx context.Context) ([]model.Event, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.cfg.URL, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Accept", "text/calendar, */*;q=0.5")
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", s.cfg.URL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch %s: unexpected status %s", s.cfg.URL, resp.Status)
	}
	body, err := readBody(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if !strings.Contains(string(body), "BEGIN:VCALENDAR") {
		return nil, fmt.Errorf("%s is not an iCalendar file", s.cfg.URL)
	}

	days := s.cfg.DaysAhead
	if days <= 0 {
		days = defaultICalWindowDays
	}
	now := time.Now()
	from := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, model.Local)
	to := from.AddDate(0, 0, days+1)

	return parseICal(string(body), s.cfg, from, to, now.UTC())
}

// ---- parsing ----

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

// parseICalTime returns the instant and whether it is a date-only value.
func parseICalTime(p icalProp, calTZ string) (time.Time, bool, error) {
	v := strings.TrimSpace(p.value)
	if strings.EqualFold(p.params["VALUE"], "DATE") || len(v) == 8 {
		t, err := time.ParseInLocation("20060102", v, model.Local)
		return t, true, err
	}
	if strings.HasSuffix(v, "Z") {
		t, err := time.Parse("20060102T150405Z", v)
		return t, false, err
	}
	loc := model.Local
	tz := p.params["TZID"]
	if tz == "" {
		tz = calTZ
	}
	if tz != "" {
		if l, err := time.LoadLocation(strings.TrimPrefix(tz, "/")); err == nil {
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

func parseICal(body string, cfg config.SourceConfig, from, to time.Time, now time.Time) ([]model.Event, error) {
	if err := checkICalSize(body); err != nil {
		return nil, err
	}
	vevents, calTZ := parseCalendar(body)
	if err := checkItemCount(len(vevents)); err != nil {
		return nil, err
	}
	if cfg.ICalUTCAs != "" {
		shift, err := parseUTCAs(cfg.ICalUTCAs)
		if err != nil {
			return nil, err
		}
		shiftUTCTimes(vevents, shift)
	}

	// RECURRENCE-ID overrides: UID -> set of replaced occurrence starts.
	overridden := map[string]map[int64]bool{}
	for _, v := range vevents {
		if rid, ok := v.first("RECURRENCE-ID"); ok {
			if t, _, err := parseICalTime(rid, calTZ); err == nil {
				uid := v.text("UID")
				if overridden[uid] == nil {
					overridden[uid] = map[int64]bool{}
				}
				overridden[uid][t.Unix()] = true
			}
		}
	}

	// Plain events (no RRULE, no RECURRENCE-ID) sharing one UID: against
	// the spec, but some exporters (e.g. the Land Berlin event calendar)
	// write every date of a series as its own VEVENT with the series' UID.
	// Those get per-date ids below, or Dedupe would keep only one of them.
	plainUIDs := map[string]int{}
	for _, v := range vevents {
		_, isOverride := v.first("RECURRENCE-ID")
		_, hasRule := v.first("RRULE")
		if !isOverride && !hasRule {
			plainUIDs[v.text("UID")]++
		}
	}

	var events []model.Event
	for _, v := range vevents {
		dtstart, ok := v.first("DTSTART")
		if !ok {
			continue
		}
		start, allDay, err := parseICalTime(dtstart, calTZ)
		if err != nil {
			log.Printf("source %q: skipping event %q: DTSTART: %v", cfg.Name, v.text("SUMMARY"), err)
			continue
		}

		var length time.Duration
		if dtend, ok := v.first("DTEND"); ok {
			if end, _, err := parseICalTime(dtend, calTZ); err == nil {
				length = end.Sub(start)
			}
		} else if dur, ok := v.first("DURATION"); ok {
			if d, ok := parseDuration(dur.value); ok {
				length = d
			}
		}

		uid := v.text("UID")
		rid, isOverride := v.first("RECURRENCE-ID")
		rr, hasRule := v.first("RRULE")
		recurring := hasRule && !isOverride

		starts := []time.Time{start}
		if recurring {
			// An occurrence that began before the window can still run into it.
			starts = expandRRule(start, rr.value, exdates(v, calTZ), from.Add(-max(length, 0)), to)
		}

		for _, occ := range starts {
			if occ.Add(length).Before(from) || !occ.Before(to) {
				continue
			}
			if recurring && overridden[uid][occ.Unix()] {
				continue // replaced by its own RECURRENCE-ID event
			}
			ev := buildICalEvent(v, cfg, occ, length, allDay, now)
			ev.Cancelled = strings.EqualFold(strings.TrimSpace(v.text("STATUS")), "CANCELLED")
			// Stable per-occurrence ids; an override keeps the id of the
			// occurrence it replaces.
			switch {
			case recurring:
				ev.Source.SourceID = uid + "|" + occ.UTC().Format("20060102T150405")
			case isOverride:
				if t, _, err := parseICalTime(rid, calTZ); err == nil {
					ev.Source.SourceID = uid + "|" + t.UTC().Format("20060102T150405")
				}
			case plainUIDs[uid] > 1:
				ev.Source.SourceID = uid + "|" + occ.UTC().Format("20060102T150405")
			}
			events = append(events, splitDays(ev, occ, length, allDay, from, to)...)
			// Recurring and multi-day events count with every day they add,
			// for the calendar as a whole: maxOccurrences only bounds one
			// event.
			if err := checkItemCount(len(events)); err != nil {
				return nil, err
			}
		}
	}
	return events, nil
}

func exdates(v vevent, calTZ string) map[int64]bool {
	out := map[int64]bool{}
	for _, p := range v.props["EXDATE"] {
		for _, val := range strings.Split(p.value, ",") {
			q := p
			q.value = val
			if t, _, err := parseICalTime(q, calTZ); err == nil {
				out[t.Unix()] = true
			}
		}
	}
	return out
}

func buildICalEvent(v vevent, cfg config.SourceConfig, start time.Time, length time.Duration, allDay bool, now time.Time) model.Event {
	ev := model.Event{
		Title:          textclean.CleanText(v.text("SUMMARY")),
		Description:    textclean.CleanMultiline(v.text("DESCRIPTION")),
		URL:            strings.TrimSpace(v.text("URL")),
		Image:          icalImage(v),
		Organizer:      cfg.Organizer,
		Price:          model.Price{Free: false, Amount: nil},
		FamilyFriendly: cfg.FamilyFriendly,
		Source:         model.SourceRef{Name: cfg.Name, SourceID: v.text("UID")},
		LastSeen:       now,
	}
	if cats := v.text("CATEGORIES"); cats != "" {
		ev.Category = textclean.CleanText(strings.SplitN(cats, ",", 2)[0])
	}
	if org, ok := v.first("ORGANIZER"); ok {
		if org.params["CN"] != "" {
			ev.Organizer = textclean.CleanText(org.params["CN"])
		} else if name := textclean.CleanText(unescapeText(org.value)); name != "" && !uriValueRe.MatchString(name) {
			// Against the spec (ORGANIZER is a mailto: address), but some
			// exporters write the organiser's name as the value.
			ev.Organizer = name
		}
	}

	// Location: Apple's structured location carries name and address
	// separately; plain LOCATION is one free-text string.
	if apple, ok := v.first("X-APPLE-STRUCTURED-LOCATION"); ok && apple.params["X-TITLE"] != "" {
		ev.Location = model.Location{
			Name:    textclean.CleanText(unescapeText(apple.params["X-TITLE"])),
			Address: textclean.CleanText(unescapeText(apple.params["X-ADDRESS"])),
		}
	} else if loc, ok := icalLocation(v); ok {
		ev.Location = loc
	} else {
		ev.Location = model.Location{Name: cfg.LocationDefault}
	}
	if p, ok := v.first("GEO"); ok {
		if lat, lng, ok := parseGeo(p.value); ok {
			ev.Location.Lat, ev.Location.Lng = &lat, &lng
		}
	}

	if allDay {
		ev.Date = start.Format("2006-01-02")
		return ev
	}
	ev.Date, ev.StartTime = model.LocalParts(start)
	// Some exporters (e.g. Events Manager) set DTEND == DTSTART when there's
	// no real end time: treat a zero/negative length as "no end".
	if length > 0 {
		end := start.Add(length)
		endDate, endTime := model.LocalParts(end)
		if endDate == ev.Date {
			ev.EndTime = endTime
		}
	}
	return ev
}

// parseGeo reads a GEO value, "lat;lng" in degrees (RFC 5545 3.8.1.6).
// Values out of range, not numeric or 0;0 (an exporter's placeholder) are
// not coordinates.
func parseGeo(s string) (lat, lng float64, ok bool) {
	latS, lngS, found := strings.Cut(strings.TrimSpace(s), ";")
	if !found {
		return 0, 0, false
	}
	lat, err1 := strconv.ParseFloat(strings.TrimSpace(latS), 64)
	lng, err2 := strconv.ParseFloat(strings.TrimSpace(lngS), 64)
	switch {
	case err1 != nil || err2 != nil:
		return 0, 0, false
	case math.IsNaN(lat) || math.IsNaN(lng) || lat < -90 || lat > 90 || lng < -180 || lng > 180:
		return 0, 0, false
	case lat == 0 && lng == 0:
		return 0, 0, false
	}
	return lat, lng, true
}

var uriValueRe = regexp.MustCompile(`(?i)^(mailto|https?|urn|tel|sip):`)

// icalLocation reads LOCATION as one free-text name - or, when unfold kept
// the exporter's bare-LF + tab parts as raw line breaks (kirche-mv.de:
// "* Venue" / "* Street 1" / "* 12345 City"), the first part as the name
// and the others as the address, without the list markers.
func icalLocation(v vevent) (model.Location, bool) {
	p, ok := v.first("LOCATION")
	if !ok {
		return model.Location{}, false
	}
	raws := strings.Split(p.value, "\n")
	if len(raws) == 1 {
		name := textclean.CleanText(unescapeText(p.value))
		return model.Location{Name: name}, name != ""
	}
	var parts []string
	for _, raw := range raws {
		part := strings.TrimSpace(strings.TrimLeft(textclean.CleanText(unescapeText(raw)), "*•"))
		if part != "" {
			parts = append(parts, part)
		}
	}
	if len(parts) == 0 {
		return model.Location{}, false
	}
	return model.Location{Name: parts[0], Address: strings.Join(parts[1:], ", ")}, true
}

// icalImage returns the URL of the event's image: the first IMAGE property
// (RFC 7986) given as a URI, else the first ATTACH whose FMTTYPE is an
// image. Inline (base64) images are skipped; the image is only referenced,
// never copied.
func icalImage(v vevent) string {
	for _, p := range v.props["IMAGE"] {
		if !strings.EqualFold(p.params["ENCODING"], "BASE64") && !strings.EqualFold(p.params["VALUE"], "BINARY") {
			return strings.TrimSpace(p.value)
		}
	}
	for _, p := range v.props["ATTACH"] {
		if strings.HasPrefix(strings.ToLower(p.params["FMTTYPE"]), "image/") && !strings.EqualFold(p.params["ENCODING"], "BASE64") {
			return strings.TrimSpace(p.value)
		}
	}
	return ""
}

// splitDays turns an occurrence that spans several days (an exhibition
// 2 Oct - 31 Dec, a weekend festival) into one event per day inside the
// fetch window, the way sources such as infomax report them. As a single
// event it would carry only its start date and be dropped as past once
// that day is over, although it is still running. The first day keeps the
// start time; the following days are all-day. Each day gets its own stable
// id (<occurrence id>|YYYY-MM-DD).
//
// A timed event shorter than 24 hours (a party 22:00 - 03:00) stays one
// event on its start day.
func splitDays(ev model.Event, start time.Time, length time.Duration, allDay bool, from, to time.Time) []model.Event {
	var first, last time.Time
	if allDay {
		// DTEND of an all-day event is exclusive; round so a DURATION in
		// hours across a DST change still counts whole days.
		n := int(math.Round(length.Hours() / 24))
		if n <= 1 {
			return []model.Event{ev}
		}
		first, last = start, start.AddDate(0, 0, n-1)
	} else {
		if length < 24*time.Hour {
			return []model.Event{ev}
		}
		first = start.In(model.Local)
		last = start.Add(length - time.Nanosecond).In(model.Local)
	}

	fromDay := from.In(model.Local).Format("2006-01-02")
	toDay := to.In(model.Local).Format("2006-01-02") // exclusive
	lastDay := last.Format("2006-01-02")
	id := ev.Source.SourceID
	var out []model.Event
	for d := time.Date(first.Year(), first.Month(), first.Day(), 0, 0, 0, 0, model.Local); ; d = d.AddDate(0, 0, 1) {
		day := d.Format("2006-01-02")
		if day > lastDay || day >= toDay {
			break
		}
		if day < fromDay {
			continue
		}
		e := ev
		if day != ev.Date {
			e.Date, e.StartTime, e.EndTime = day, "", ""
		}
		e.Source.SourceID = id + "|" + day
		out = append(out, e)
	}
	return out
}

// ---- RRULE ----

var weekdays = map[string]time.Weekday{
	"SU": time.Sunday, "MO": time.Monday, "TU": time.Tuesday, "WE": time.Wednesday,
	"TH": time.Thursday, "FR": time.Friday, "SA": time.Saturday,
}

// expandRRule returns the occurrence starts of a recurring event from
// `from` on and before `to`. Occurrences before `from` are counted, so
// COUNT is honoured, but not returned and not held against
// maxOccurrences: a series that began years ago still shows its dates in
// the window. Unsupported rule parts make it fall back to the first
// occurrence only, with a log line.
func expandRRule(start time.Time, rule string, ex map[int64]bool, from, to time.Time) []time.Time {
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
		if t, _, err := parseICalTime(icalProp{value: u, params: map[string]string{}}, ""); err == nil {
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
