package sources

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"openlitfass/backend/internal/days"
	"openlitfass/backend/internal/langtag"
	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/strictjson"
)

// inboxSource turns hand-authored JSON files in the instance's inbox/
// directory into events (commit a file, it shows up in data/events.json on
// the next run; see https://docs.openlitfass.org/?page=inbox for the file format) - the
// manual counterpart to the automated rss/json/wcs sources, for one-off
// events that don't come from any feed (a flyer, a phone call, a personal
// tip).
//
// Unlike every other Source, it has a side effect: once an event's date is
// in the past - the same point at which withCommonFilters would drop it
// from the output anyway - Fetch deletes the file that produced it, so the
// inbox directory cleans itself up over time instead of accumulating stale
// entries forever.
//
// That cleanup is deliberately tied to "this event is now in the past",
// not to "this file was processed once": a fetch run (internal/app) recomputes
// data/events.json fresh from every source's current Fetch() result on
// every run, nothing is merged in from the previous file. Deleting the
// file right after the first successful run would make the event vanish
// from the very next run - there'd be no source left to reproduce it -
// instead of staying visible until its date actually passes. Keeping the
// file in place and re-reading it every run is what makes the event
// persist; date-based deletion is the earliest point where removing the
// file has no visible effect.
type inboxSource struct {
	dir          string
	holidaysPath string
	clock        model.Clock
	log          *slog.Logger
}

// newInboxSource reads inbox files from dir; holidaysPath is the instance's
// holidays.json with the named day lists for "repeat" (may be missing);
// clk decides which files are past; l receives the log lines (nil: not
// logged).
func newInboxSource(dir, holidaysPath string, clk model.Clock, l *slog.Logger) *inboxSource {
	return &inboxSource{dir: dir, holidaysPath: holidaysPath, clock: clk, log: logging.OrDiscard(l)}
}

func (s *inboxSource) Name() string { return "inbox" }

// Fetch reads every *.json file in dir (skipping *.example.json templates),
// parses each into a model.Event, and deletes any whose event date has
// already passed. A missing directory yields zero events, not an error -
// same convention as config.LoadDir for <instance>/sources/ - but is
// logged as a warning, as it may be a wrongly mounted instance directory.
// An existing directory logs the number of events it loaded, also none.
//
// A single malformed file is logged and left in place (not deleted, so
// nothing is silently lost) rather than failing the whole run - the same
// resilience pattern used throughout internal/config and internal/sources
// for other kinds of bad input.
func (s *inboxSource) Fetch(_ context.Context) ([]model.Event, error) {
	entries, err := os.ReadDir(s.dir)
	if os.IsNotExist(err) {
		s.log.Warn("inbox directory does not exist, no inbox events", slog.String("dir", s.dir))
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", s.dir, err)
	}
	// A broken holidays.json fails the whole source, so the previous run's
	// events are carried over instead of recurring events losing their
	// exceptions.
	lists, err := days.LoadLists(s.holidaysPath)
	if err != nil {
		return nil, err
	}

	clk := s.clock.Frozen()
	today := clk.Today()
	now := clk.Now().UTC()

	var events []model.Event
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasSuffix(name, ".json") || strings.HasSuffix(name, ".example.json") {
			continue
		}
		path := filepath.Join(s.dir, name)

		evs, last, err := parseInboxFile(path, now, today, lists, s.log)
		if err != nil {
			s.log.Error("inbox file invalid, left in place: fix and re-commit", slog.String("file", path), logging.Err(err))
			continue
		}

		if last < today {
			// Past its (last) date - withCommonFilters would drop it anyway,
			// so there's nothing left for this file to contribute. Clean it
			// up instead of leaving it to accumulate indefinitely.
			if err := os.Remove(path); err != nil {
				s.log.Warn("inbox file past its last date, could not remove it", slog.String("file", path), slog.String("last_date", last), logging.Err(err))
			} else {
				s.log.Info("inbox file past its last date, removed", slog.String("file", path), slog.String("last_date", last))
			}
			continue
		}

		events = append(events, evs...)
	}
	s.log.Info("inbox loaded", slog.String("dir", s.dir), slog.Int("events", len(events)))
	return events, nil
}

// inboxRepeat turns one inbox file into recurring events (opening hours,
// a weekly workshop, ...) instead of a single one:
//
//	"repeat": {
//	  "weekdays": ["mo", "di", "mi", "do", "fr"],
//	  "from": "2026-10-01", "until": "2027-03-31",  // or a yearly season: "04-01" .. "09-30"
//	  "dates": ["feiertage"],                        // additional days
//	  "except": ["12-24", "easter-2"],               // days to leave out
//	  "daysAhead": 60                                // how far ahead to generate (default 60, at most 3653)
//	}
//
// "dates" and "except" take day patterns (see days.Pattern) and names of
// lists from <instance>/holidays.json. "until" is optional; without it the
// series is open-ended. "date" is not needed then. Each occurrence gets its
// own stable ID (<file name>@<date>, see inboxID). The file is deleted once "until" (or
// the last of "dates") has passed; open-ended, seasonal and pattern-based
// files never expire.
type inboxRepeat struct {
	Weekdays  []string `json:"weekdays"`
	From      string   `json:"from"`
	Until     string   `json:"until"`
	Dates     []string `json:"dates"`
	Except    []string `json:"except"`
	DaysAhead int      `json:"daysAhead"`
}

// inboxFile is the shape of an inbox file: the event fields plus "repeat".
type inboxFile struct {
	model.Event
	Repeat *inboxRepeat `json:"repeat"`
	// ID and LastSeen are ignored (an event copied from data/events.json may
	// have them).
	ID       json.RawMessage `json:"id"`
	LastSeen json.RawMessage `json:"lastSeen"`
}

// The window of "repeat" in days: the default, and the most a file can ask
// for.
const (
	defaultRepeatDaysAhead = 60
	maxRepeatDaysAhead     = 3653 // ten years and one day
)

// neverExpires is the "last" date of a file that is never deleted
// automatically. It sorts after every real date.
const neverExpires = "9999-12-31"

var weekdayNames = map[string]time.Weekday{
	"so": time.Sunday, "su": time.Sunday, "sun": time.Sunday,
	"mo": time.Monday, "mon": time.Monday,
	"di": time.Tuesday, "tu": time.Tuesday, "tue": time.Tuesday,
	"mi": time.Wednesday, "we": time.Wednesday, "wed": time.Wednesday,
	"do": time.Thursday, "th": time.Thursday, "thu": time.Thursday,
	"fr": time.Friday, "fri": time.Friday,
	"sa": time.Saturday, "sat": time.Saturday,
}

// repeatRange is the period in which "weekdays" apply: either a fixed span
// (until may be open) or a season that recurs every year.
type repeatRange struct {
	seasonal        bool
	from, until     time.Time // fixed span; until is zero when open-ended
	fromMD, untilMD int       // season as month*100+day
}

func parseRepeatRange(from, until string) (repeatRange, error) {
	if from == "" {
		return repeatRange{}, errors.New(`repeat: "weekdays" needs "from"`)
	}
	if fromMonth, fromDay, ok := yearlyDay(from); ok {
		untilMonth, untilDay, ok := yearlyDay(until)
		if !ok {
			return repeatRange{}, fmt.Errorf(`repeat: seasonal "from" %q needs "until" as MM-DD too`, from)
		}
		return repeatRange{seasonal: true, fromMD: int(fromMonth)*100 + fromDay, untilMD: int(untilMonth)*100 + untilDay}, nil
	}
	var r repeatRange
	var err error
	if r.from, err = time.Parse("2006-01-02", from); err != nil {
		return r, fmt.Errorf(`repeat: invalid "from" %q (want YYYY-MM-DD or MM-DD)`, from)
	}
	if until != "" {
		if r.until, err = time.Parse("2006-01-02", until); err != nil {
			return r, fmt.Errorf(`repeat: invalid "until" %q (want YYYY-MM-DD, or MM-DD together with "from")`, until)
		}
	}
	return r, nil
}

// yearlyDay parses s as a day that recurs every year ("04-01").
func yearlyDay(s string) (month time.Month, day int, ok bool) {
	p, err := days.ParsePattern(s)
	if err != nil {
		return 0, 0, false
	}
	return p.MonthDay()
}

func (r repeatRange) contains(d time.Time) bool {
	if r.seasonal {
		md := int(d.Month())*100 + d.Day()
		if r.fromMD <= r.untilMD {
			return md >= r.fromMD && md <= r.untilMD
		}
		return md >= r.fromMD || md <= r.untilMD // across the turn of the year
	}
	return !d.Before(r.from) && (r.until.IsZero() || !d.After(r.until))
}

// window is the number of days after today that occurrences are generated
// for: "daysAhead" within its limits.
func (r inboxRepeat) window() int {
	if r.DaysAhead <= 0 {
		return defaultRepeatDaysAhead
	}
	return min(r.DaysAhead, maxRepeatDaysAhead)
}

// occurrences lists the dates of r between today and today+daysAhead, minus
// r.Except - sorted, and the last date the file is relevant for
// (neverExpires if it keeps producing dates).
//
//nolint:gocognit // accepted: over the size or complexity limit, split when next changed
func (r inboxRepeat) occurrences(today string, lists days.Lists) (dates []string, last string, err error) {
	weekdays := map[time.Weekday]bool{}
	for _, w := range r.Weekdays {
		d, ok := weekdayNames[strings.ToLower(strings.TrimSpace(w))]
		if !ok {
			return nil, "", fmt.Errorf("repeat: unknown weekday %q (use mo, di, mi, do, fr, sa, so)", w)
		}
		weekdays[d] = true
	}
	if len(weekdays) == 0 && len(r.Dates) == 0 {
		return nil, "", errors.New(`repeat: needs "weekdays" (with "from") or "dates"`)
	}
	extra, err := lists.Expand(r.Dates)
	if err != nil {
		return nil, "", fmt.Errorf(`repeat: "dates": %w`, err)
	}
	except, err := lists.Expand(r.Except)
	if err != nil {
		return nil, "", fmt.Errorf(`repeat: "except": %w`, err)
	}

	var rng repeatRange
	if len(weekdays) > 0 {
		if rng, err = parseRepeatRange(r.From, r.Until); err != nil {
			return nil, "", err
		}
		if rng.seasonal || r.Until == "" {
			last = neverExpires
		} else {
			last = r.Until
		}
	}
	for _, p := range extra {
		if date, once := p.Date(); !once {
			last = neverExpires
		} else if date > last {
			last = date
		}
	}

	start, _ := time.Parse("2006-01-02", today)
	end := start.AddDate(0, 0, r.window())
	matchesAny := func(ps []days.Pattern, d time.Time) bool {
		for _, p := range ps {
			if p.Matches(d) {
				return true
			}
		}
		return false
	}
	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		in := (weekdays[d.Weekday()] && rng.contains(d)) || matchesAny(extra, d)
		if in && !matchesAny(except, d) {
			dates = append(dates, d.Format("2006-01-02"))
		}
	}
	return dates, last, nil
}

// parseInboxFile decodes one inbox file into a model.Event. The JSON shape
// mirrors model.Event's own public fields directly (title, description,
// category, date/startTime/endTime as plain "YYYY-MM-DD"/"HH:MM" strings -
// no timezone conversion, since a human is typing instance-local wall-clock
// time directly - location, price, organizer, url, ticketRequired,
// registrationRequired, familyFriendly, cancelled, postponed, soldOut).
// id/source/lastSeen are ignored if present and always set here; an "id"
// is logged as a warning.
//
// With "repeat" (see inboxRepeat) the file yields one event per occurrence.
// last is the date after which the file can be deleted.
func parseInboxFile(path string, now time.Time, today string, lists days.Lists, l *slog.Logger) (evs []model.Event, last string, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, "", fmt.Errorf("read: %w", err)
	}
	var wrap struct {
		Repeat *inboxRepeat    `json:"repeat"`
		ID     json.RawMessage `json:"id"`
	}
	if err := json.Unmarshal(data, &wrap); err != nil {
		return nil, "", fmt.Errorf("invalid json: %w", err)
	}
	if err := strictjson.Check(data, &inboxFile{}); err != nil {
		return nil, "", err
	}
	if wrap.ID != nil {
		l.Warn(`inbox file has an "id" field, ignored: the id comes from the file name`, slog.String("file", path))
	}
	if wrap.Repeat == nil {
		ev, err := parseInboxEvent(data, path, now)
		if err != nil {
			return nil, "", err
		}
		return []model.Event{ev}, ev.Date, nil
	}
	tmpl, err := parseInboxTemplate(data, path, now)
	if err != nil {
		return nil, "", err
	}
	if wrap.Repeat.DaysAhead > maxRepeatDaysAhead {
		l.Warn(`inbox file asks for too large a "daysAhead", using the maximum`, slog.String("file", path), slog.Int("daysAhead", wrap.Repeat.DaysAhead), slog.Int("max", maxRepeatDaysAhead))
	}
	dates, last, err := wrap.Repeat.occurrences(today, lists)
	if err != nil {
		return nil, "", err
	}
	for _, d := range dates {
		ev := tmpl
		ev.Date = d
		ev.ID = tmpl.ID + "@" + d
		ev.Source.SourceID = tmpl.Source.SourceID + "@" + d
		evs = append(evs, ev)
	}
	return evs, last, nil
}

// parseInboxEvent decodes the event fields of a one-off inbox file, which
// must carry a valid "date".
func parseInboxEvent(data []byte, path string, now time.Time) (model.Event, error) {
	ev, err := parseInboxTemplate(data, path, now)
	if err != nil {
		return model.Event{}, err
	}
	if _, err := time.Parse("2006-01-02", ev.Date); err != nil {
		return model.Event{}, fmt.Errorf(`invalid "date" (want YYYY-MM-DD): %w`, err)
	}
	return ev, nil
}

// parseInboxTemplate decodes the event fields of one inbox file without
// checking "date": a repeating file takes its dates from "repeat".
func parseInboxTemplate(data []byte, path string, now time.Time) (model.Event, error) {

	// Decoded separately (not just via the model.Event unmarshal below) so
	// we can tell "price omitted entirely" apart from "price explicitly
	// {}" - both produce the same Go zero value model.Price{Free: false,
	// Amount: nil}, which the frontend renders as "null €" (see
	// internal/model/event.go). Omitting price should mean "kostenlos" by
	// default, the same convention mapping.PriceRule uses when no amount
	// path is configured.
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return model.Event{}, fmt.Errorf("invalid json: %w", err)
	}

	// The outer ID shadows model.Event's, so that a file's "id" of any type
	// is ignored.
	var file struct {
		model.Event
		ID json.RawMessage `json:"id"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return model.Event{}, fmt.Errorf("invalid json: %w", err)
	}
	ev := file.Event
	if _, ok := raw["price"]; !ok {
		ev.Price = model.Price{Free: true, Amount: nil}
	}
	ev.Price = ev.Price.Normalize()
	if ev.Postponed {
		ev.Cancelled = true
	}

	if strings.TrimSpace(ev.Title) == "" {
		return model.Event{}, errors.New(`missing "title"`)
	}
	if ev.Language != "" {
		tag, err := langtag.Parse(ev.Language)
		if err != nil {
			return model.Event{}, fmt.Errorf("language: %w, got %q", err, ev.Language)
		}
		ev.Language = tag
	}
	ev.DescriptionLanguage = "" // set by the merge only
	// The file name (without extension) is this event's identity: inside the
	// inbox as it is (Dedupe), in public as inboxID makes it.
	base := strings.TrimSuffix(filepath.Base(path), ".json")
	ev.ID = inboxID(base)
	ev.Source = model.SourceRef{Name: "inbox", SourceID: base}
	ev.LastSeen = now

	return ev, nil
}

// The public id of an inbox event is made from the file name without
// ".json", never from its content, so that editing the event keeps shared
// links, saved events and calendar entries. It is used in links and as a
// file name (static pages, calendar feeds):
//
//   - A name of up to maxInboxSlug lower-case ASCII letters, digits, "-"
//     and "_", starting with a letter or digit, is the id as it is.
//   - Any other name, and one the app or Windows reserves, becomes a slug
//     (model.NormalizeTitle, words joined with "-") followed by a hash of
//     the name, so that names which differ only in case or punctuation
//     keep apart.
//
// A repeating file appends "@<date>" for each occurrence.
const maxInboxSlug = 100

var (
	plainInboxName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)
	// reservedInboxName are the page of the events next to the static ones,
	// the former addresses that /#<id> shares (web/js/start.js) and the
	// device names of Windows.
	reservedInboxName = regexp.MustCompile(`^(index|gemerkt|ueber|einstellungen|orte|con|prn|aux|nul|com[0-9]|lpt[0-9])$`)
)

func inboxID(name string) string {
	if len(name) <= maxInboxSlug && plainInboxName.MatchString(name) && !reservedInboxName.MatchString(name) {
		return name
	}
	slug := strings.ReplaceAll(model.NormalizeTitle(name), " ", "-")
	if len(slug) > maxInboxSlug {
		slug = strings.TrimRight(slug[:maxInboxSlug], "-")
	}
	if slug == "" {
		slug = "termin"
	}
	return slug + "-" + nameHash(name)
}

func nameHash(name string) string {
	sum := sha256.Sum256([]byte(name))
	return hex.EncodeToString(sum[:4])
}
