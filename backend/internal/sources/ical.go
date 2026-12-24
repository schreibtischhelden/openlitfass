package sources

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/httpfetch"
	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/textclean"
)

// icalSource reads an iCalendar (.ics, RFC 5545) feed - the export format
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
type icalSource struct {
	cfg config.Source
	run Run
}

func newICalSource(cfg config.Source, run Run) *icalSource {
	return &icalSource{cfg: cfg, run: run}
}

func (s *icalSource) Name() string { return s.cfg.Name }

// defaultICalWindowDays bounds RRULE expansion when the source sets no
// daysAhead; maxOccurrences bounds the occurrences of one event inside the
// window in any case.
const (
	defaultICalWindowDays = 180
	maxOccurrences        = 500
)

func (s *icalSource) Fetch(ctx context.Context) ([]model.Event, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.cfg.URL, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Accept", "text/calendar, */*;q=0.5")
	resp, err := s.run.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", s.cfg.URL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch %s: unexpected status %s", s.cfg.URL, resp.Status)
	}
	body, err := httpfetch.ReadBody(resp.Body)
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
	clk := s.run.Clock.Frozen()
	now := clk.LocalNow()
	from := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, clk.Loc)
	to := from.AddDate(0, 0, days+1)

	return parseICal(string(body), s.cfg, from, to, clk, s.run.MaxEvents, s.run.Log)
}

//nolint:funlen,gocognit // accepted: over the size or complexity limit, split when next changed
//revive:disable-next-line:argument-limit accepted: over the argument limit, reduced when next changed
func parseICal(body string, cfg config.Source, from, to time.Time, clk model.Clock, maxEvents int, l *slog.Logger) ([]model.Event, error) {
	l = logging.OrDiscard(l)
	if err := checkICalSize(body); err != nil {
		return nil, err
	}
	vevents, calTZ := parseCalendar(body)
	if err := checkItemCount(len(vevents), maxEvents); err != nil {
		return nil, err
	}
	if cfg.ICalUTCAs != "" {
		shift, err := parseUTCAs(cfg.ICalUTCAs)
		if err != nil {
			return nil, err
		}
		shiftUTCTimes(vevents, shift)
	}

	zones := zoneCache{}

	// RECURRENCE-ID overrides: UID -> set of replaced occurrence starts.
	overridden := map[string]map[int64]bool{}
	for _, v := range vevents {
		if rid, ok := v.first("RECURRENCE-ID"); ok {
			if t, _, err := parseICalTime(rid, calTZ, clk.Loc, zones); err == nil {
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
		start, allDay, err := parseICalTime(dtstart, calTZ, clk.Loc, zones)
		if err != nil {
			l.Warn("skipping event with invalid DTSTART", slog.String("source", cfg.Name), logging.Text("title", v.text("SUMMARY")), logging.Err(err))
			continue
		}

		var length time.Duration
		if dtend, ok := v.first("DTEND"); ok {
			if end, _, err := parseICalTime(dtend, calTZ, clk.Loc, zones); err == nil {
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
			var err error
			starts, err = expandRRule(start, rr.value, exdates(v, calTZ, clk.Loc, zones), rruleWindow{from: from.Add(-max(length, 0)), to: to, loc: clk.Loc})
			if err != nil {
				l.Warn("RRULE not supported, using first occurrence only", slog.String("source", cfg.Name), logging.Text("title", v.text("SUMMARY")), logging.Err(err))
			}
		}

		for _, occ := range starts {
			if occ.Add(length).Before(from) || !occ.Before(to) {
				continue
			}
			if recurring && overridden[uid][occ.Unix()] {
				continue // replaced by its own RECURRENCE-ID event
			}
			ev := buildICalEvent(v, cfg, occ, length, allDay, clk)
			ev.Cancelled = strings.EqualFold(strings.TrimSpace(v.text("STATUS")), "CANCELLED")
			// Stable per-occurrence ids; an override keeps the id of the
			// occurrence it replaces.
			switch {
			case recurring:
				ev.Source.SourceID = uid + "|" + occ.UTC().Format("20060102T150405")
			case isOverride:
				if t, _, err := parseICalTime(rid, calTZ, clk.Loc, zones); err == nil {
					ev.Source.SourceID = uid + "|" + t.UTC().Format("20060102T150405")
				}
			case plainUIDs[uid] > 1:
				ev.Source.SourceID = uid + "|" + occ.UTC().Format("20060102T150405")
			}
			events = append(events, splitDays(ev, occ, length, allDay, from, to, clk.Loc)...)
			// Recurring and multi-day events count with every day they add,
			// for the calendar as a whole: maxOccurrences only bounds one
			// event.
			if err := checkItemCount(len(events), maxEvents); err != nil {
				return nil, err
			}
		}
	}
	return events, nil
}

func exdates(v vevent, calTZ string, loc *time.Location, zones zoneCache) map[int64]bool {
	out := map[int64]bool{}
	for _, p := range v.props["EXDATE"] {
		for _, val := range strings.Split(p.value, ",") {
			q := p
			q.value = val
			if t, _, err := parseICalTime(q, calTZ, loc, zones); err == nil {
				out[t.Unix()] = true
			}
		}
	}
	return out
}

//revive:disable-next-line:argument-limit accepted: over the argument limit, reduced when next changed
func buildICalEvent(v vevent, cfg config.Source, start time.Time, length time.Duration, allDay bool, clk model.Clock) model.Event {
	ev := model.Event{
		Title:          textclean.CleanText(v.text("SUMMARY")),
		Description:    textclean.CleanMultiline(v.text("DESCRIPTION")),
		URL:            strings.TrimSpace(v.text("URL")),
		Image:          icalImage(v),
		Organizer:      cfg.Organizer,
		Price:          model.Price{Free: false, Amount: nil},
		FamilyFriendly: cfg.FamilyFriendly,
		Source:         model.SourceRef{Name: cfg.Name, SourceID: v.text("UID")},
		LastSeen:       clk.Now().UTC(),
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
	ev.Date, ev.StartTime = clk.LocalParts(start)
	// Some exporters (e.g. Events Manager) set DTEND == DTSTART when there's
	// no real end time: treat a zero/negative length as "no end".
	if length > 0 {
		end := start.Add(length)
		endDate, endTime := clk.LocalParts(end)
		// The second case is a party past midnight; an end days later is
		// left to splitDays.
		if endDate == ev.Date || length < 24*time.Hour {
			ev.EndTime = model.EndClock(ev.Date, ev.StartTime, endDate, endTime)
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
//
//revive:disable-next-line:argument-limit accepted: over the argument limit, reduced when next changed
func splitDays(ev model.Event, start time.Time, length time.Duration, allDay bool, from, to time.Time, loc *time.Location) []model.Event {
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
		first = start.In(loc)
		last = start.Add(length - time.Nanosecond).In(loc)
	}

	fromDay := from.In(loc).Format("2006-01-02")
	toDay := to.In(loc).Format("2006-01-02") // exclusive
	lastDay := last.Format("2006-01-02")
	id := ev.Source.SourceID
	var out []model.Event
	for d := time.Date(first.Year(), first.Month(), first.Day(), 0, 0, 0, 0, loc); ; d = d.AddDate(0, 0, 1) {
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
