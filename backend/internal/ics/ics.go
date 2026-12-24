// Package ics writes events as iCalendar (RFC 5545) files: the feeds
// build-site publishes for calendar apps to subscribe to, and the file
// behind the app's "In Kalender" button. Both use this one writer, so
// escaping, time zones and UIDs are the same everywhere.
package ics

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/textclean"
)

// CancelledPrefix starts the summary of a cancelled event, as in the app.
const CancelledPrefix = "Abgesagt: "

// PostponedPrefix replaces CancelledPrefix for a postponed event.
const PostponedPrefix = "Verschoben: "

// SoldOutNote starts the description of a sold-out event: iCalendar has
// no status for it.
const SoldOutNote = "Ausverkauft."

// RefreshInterval is how often calendar apps are asked to reload a feed.
const RefreshInterval = "PT6H"

// Calendar is one .ics file.
type Calendar struct {
	// Name is the calendar's display name (X-WR-CALNAME); "" for a single
	// event download.
	Name        string
	Description string
	// Host is the domain part of every UID, e.g. "weissens.ee".
	Host string
	// SiteURL (without trailing slash) is used for an event's link when
	// the event has no usable URL of its own; "" leaves such events
	// without URL.
	SiteURL string
	// Location is the instance time zone the events' wall-clock times
	// are in; required (nil is taken as UTC).
	Location *time.Location
	// Stamp is DTSTAMP of every component: when the data was fetched.
	Stamp time.Time
	// Collapse writes daily repeats as one series (see collapse).
	Collapse bool
	Events   []model.Event
	// Zones, shared by calendars rendered one after another, saves
	// computing the VTIMEZONE for each of them; nil computes it anew.
	Zones *ZoneCache
}

// Render returns the calendar as an .ics file (CRLF line ends, lines
// folded at 75 octets).
//
//nolint:funlen,gocognit // existing code over the size and complexity limits, reduced on its next change (#238)
func Render(c Calendar) []byte {
	if c.Location == nil {
		c.Location = time.UTC
	}
	w := &lineWriter{}
	w.line("BEGIN:VCALENDAR")
	w.line("VERSION:2.0")
	w.line("PRODID:-//openLitfass//DE")
	w.line("CALSCALE:GREGORIAN")
	if c.Name != "" {
		w.line("METHOD:PUBLISH")
		w.prop("X-WR-CALNAME", escapeText(oneLine(c.Name)))
		if c.Description != "" {
			w.prop("X-WR-CALDESC", escapeText(c.Description))
		}
		w.prop("X-WR-TIMEZONE", tzid(c.Location))
		w.line("REFRESH-INTERVAL;VALUE=DURATION:" + RefreshInterval)
		w.line("X-PUBLISHED-TTL:" + RefreshInterval)
	}

	var items []item
	if c.Collapse {
		items = collapse(c.Events)
	} else {
		for _, e := range c.Events {
			items = append(items, item{Event: e})
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i].Event, items[j].Event
		if a.Date != b.Date {
			return a.Date < b.Date
		}
		return a.StartTime < b.StartTime
	})

	minDate, maxDate := "", ""
	for _, it := range items {
		if clock(it.StartTime) == "" {
			continue
		}
		last := it.Date
		if len(it.Dates) > 0 {
			last = it.Dates[len(it.Dates)-1]
		}
		if minDate == "" || it.Date < minDate {
			minDate = it.Date
		}
		if last > maxDate {
			maxDate = last
		}
	}
	if minDate != "" {
		c.Zones.write(w, c.Location, minDate, maxDate)
	}

	stamp := c.Stamp.UTC().Format("20060102T150405Z")
	for _, it := range items {
		writeEvent(w, c, it, stamp)
	}
	w.line("END:VCALENDAR")
	return w.buf.Bytes()
}

//nolint:funlen,gocognit,nestif // existing code over the size and complexity limits, reduced on its next change (#238)
func writeEvent(w *lineWriter, c Calendar, it item, stamp string) {
	e := it.Event
	tz := tzid(c.Location)
	start, end := clock(e.StartTime), clock(e.EndTime)

	w.line("BEGIN:VEVENT")
	if it.UID != "" {
		w.prop("UID", escapeText(oneLine(it.UID+"@"+c.Host)))
	} else {
		w.prop("UID", escapeText(oneLine(uidOf(e)+"@"+c.Host)))
	}
	w.prop("DTSTAMP", stamp)
	switch {
	case it.Span:
		last := it.Dates[len(it.Dates)-1]
		w.line("DTSTART;VALUE=DATE:" + icsDate(e.Date))
		w.line("DTEND;VALUE=DATE:" + icsDate(nextDay(last)))
	case start != "":
		w.line("DTSTART;TZID=" + tz + ":" + icsDate(e.Date) + "T" + icsClock(start))
		// DTEND must be later than DTSTART; without one the event ends
		// when it starts.
		if end != "" && end != start {
			day := e.Date
			if model.EndsNextDay(start, end) {
				day = nextDay(day)
			}
			w.line("DTEND;TZID=" + tz + ":" + icsDate(day) + "T" + icsClock(end))
		}
	default:
		w.line("DTSTART;VALUE=DATE:" + icsDate(e.Date))
		w.line("DTEND;VALUE=DATE:" + icsDate(nextDay(e.Date)))
	}
	if len(it.Dates) > 0 && !it.Span {
		first, last := it.Dates[0], it.Dates[len(it.Dates)-1]
		w.line("RRULE:FREQ=DAILY;COUNT=" + strconv.Itoa(daysBetween(first, last)+1))
		if missing := missingDays(it.Dates); len(missing) > 0 {
			vals := make([]string, len(missing))
			for i, d := range missing {
				vals[i] = icsDate(d)
				if start != "" {
					vals[i] += "T" + icsClock(start)
				}
			}
			if start != "" {
				w.line("EXDATE;TZID=" + tz + ":" + strings.Join(vals, ","))
			} else {
				w.line("EXDATE;VALUE=DATE:" + strings.Join(vals, ","))
			}
		}
	}
	summary := e.Title
	switch {
	case e.Postponed:
		summary = PostponedPrefix + summary
	case e.Cancelled:
		summary = CancelledPrefix + summary
	}
	w.prop("SUMMARY", escapeText(summary))
	if e.Cancelled {
		w.line("STATUS:CANCELLED")
	}
	desc := e.Description
	if e.SoldOut && !e.Cancelled {
		desc = strings.TrimSpace(SoldOutNote + "\n\n" + desc)
	}
	if desc != "" {
		w.prop("DESCRIPTION", escapeText(desc))
	}
	if loc := joinNonEmpty(", ", e.Location.Name, e.Location.Address); loc != "" {
		w.prop("LOCATION", escapeText(loc))
	}
	if e.Category != "" {
		w.prop("CATEGORIES", escapeText(oneLine(e.Category)))
	}
	if u := EventURL(e, c.SiteURL); u != "" {
		w.prop("URL", u)
	}
	w.line("END:VEVENT")
}

// uidOf is the smallest of the event's id and its aliases. After a fuzzy
// merge the id is that of whichever event won (merge.Fuzzy), which
// can change between runs; the smallest id of the set does not, so
// subscribed calendars keep the entry.
func uidOf(e model.Event) string {
	id := e.ID
	for _, a := range e.Aliases {
		if a != "" && a < id {
			id = a
		}
	}
	return id
}

// EventURL is the event's own http(s) link if it is safe to put into a
// URI property, else its page in the app (siteURL/#id), else "".
func EventURL(e model.Event, siteURL string) string {
	if u := textclean.SafeURL(e.URL); u != "" {
		return u
	}
	if siteURL == "" {
		return ""
	}
	return siteURL + "/#" + url.PathEscape(e.ID)
}

// item is one VEVENT: a single event, or a daily series / date span made
// from several (Dates set, Event is the first of them).
type item struct {
	model.Event
	UID   string   // without "@host"; "" = the event's ID
	Dates []string // series: every date that takes place, ascending
	Span  bool     // all-day without gaps: one DTSTART..DTEND span
}

// Text values come from foreign feeds too: a line end or control
// character in them would start a line of its own in the file (an extra
// property, an alarm, a second event). Line ends become \n and every other
// control character goes, as in data/events.json (textclean.MultiLine);
// invalid UTF-8 is dropped as well, which a calendar file must not contain.
func cleanText(s string) string {
	return textclean.MultiLine(strings.ToValidUTF8(s, ""))
}

var textEscaper = strings.NewReplacer(`\`, `\\`, "\n", `\n`, ",", `\,`, ";", `\;`)

func escapeText(s string) string { return textEscaper.Replace(cleanText(s)) }

// oneLine is for values that must stay on one line (UID, names).
func oneLine(s string) string { return strings.Join(strings.Fields(cleanText(s)), " ") }

var validTZID = regexp.MustCompile(`^[A-Za-z0-9_+-]+(/[A-Za-z0-9_+-]+)*$`)

// tzid is a parameter value, not text: only an IANA zone name passes.
func tzid(loc *time.Location) string {
	if n := loc.String(); validTZID.MatchString(n) && n != "Local" {
		return n
	}
	return model.DefaultTimezone
}

var clockRe = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

func clock(s string) string {
	if clockRe.MatchString(s) {
		return s
	}
	return ""
}

func icsClock(c string) string { return c[:2] + c[3:] + "00" }

func icsDate(d string) string { return strings.ReplaceAll(d, "-", "") }

func parseDate(d string) time.Time {
	t, _ := time.Parse("2006-01-02", d)
	return t
}

func nextDay(d string) string { return model.NextDay(d) }

func daysBetween(a, b string) int { return int(parseDate(b).Sub(parseDate(a)).Hours()/24 + 0.5) }

func missingDays(dates []string) []string {
	var out []string
	for i := 1; i < len(dates); i++ {
		for d := nextDay(dates[i-1]); d < dates[i]; d = nextDay(d) {
			out = append(out, d)
		}
	}
	return out
}

func joinNonEmpty(sep string, parts ...string) string {
	var keep []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			keep = append(keep, p)
		}
	}
	return strings.Join(keep, sep)
}

func shortHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])[:16]
}

// lineWriter collects content lines, folding each at 75 octets without
// splitting a UTF-8 sequence.
type lineWriter struct{ buf bytes.Buffer }

func (w *lineWriter) prop(name, value string) { w.line(name + ":" + value) }

func (w *lineWriter) line(s string) {
	const limit = 75
	first := true
	for len(s) > 0 {
		room := limit
		if !first {
			room = limit - 1
			w.buf.WriteByte(' ')
		}
		if len(s) <= room {
			w.buf.WriteString(s)
			break
		}
		cut := room
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		w.buf.WriteString(s[:cut])
		w.buf.WriteString("\r\n")
		s = s[cut:]
		first = false
	}
	w.buf.WriteString("\r\n")
}
