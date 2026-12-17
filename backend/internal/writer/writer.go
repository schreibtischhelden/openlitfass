// Package writer turns collected events into the deterministic JSON files
// the frontend fetches at runtime: data/events.json (the events
// themselves) and data/categories.json (the category->pictogram
// translation, see internal/categories).
package writer

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"openlitfass/backend/internal/atomicfile"
	"openlitfass/backend/internal/categories"
	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/textclean"
)

// Format is the version of the data/events.json format written by this
// version, read by other instances ("type": "openlitfass"). Raise it only
// for a change that would make an older reader misread the file; new
// optional fields don't need it.
const Format = 1

// Output is the top-level shape of data/events.json. "events" is the only
// key the frontend reads; format and generatedAt are additive metadata it's
// free to ignore.
type Output struct {
	Format      int           `json:"format"`
	GeneratedAt time.Time     `json:"generatedAt"`
	Events      []model.Event `json:"events"`
}

// CategoriesOutput is the top-level shape of data/categories.json - see
// internal/categories for what goes into "categories" and why this file
// exists as a one-way, backend-writes/frontend-reads interface.
type CategoriesOutput struct {
	GeneratedAt time.Time          `json:"generatedAt"`
	Categories  []categories.Entry `json:"categories"`
}

// validate drops events too broken to show sensibly in the frontend
// (missing title, or a date that isn't a plausible YYYY-MM-DD) instead of
// silently writing them into data/events.json. A single source producing
// garbage for one item (a mapping typo, an unexpected null in a feed, ...)
// shouldn't corrupt the calendar - it should show up as a loud log line and
// otherwise be skipped, the same way a failing source is skipped rather
// than treated as fatal (see cmd/fetch/main.go).
func validate(events []model.Event) []model.Event {
	kept := make([]model.Event, 0, len(events))
	dropped := 0
	for _, e := range events {
		if strings.TrimSpace(e.Title) == "" || !looksLikeDate(e.Date) {
			dropped++
			continue
		}
		kept = append(kept, e)
	}
	if dropped > 0 {
		log.Printf("dropping %d event(s) with missing title or invalid date", dropped)
	}
	return kept
}

// sanitise is the last line of defence for everything that ends up in
// data/events.json, whatever produced it (mapped feeds, ical, wcs, inbox
// files, events carried over from an earlier run): control characters are
// removed from the text fields, and a link or image that is not a plain
// http(s) URL (a link may also be a mailto address) is dropped, so the event
// falls back to the instance link like one without a URL. Consumers write
// these values into HTML, JSON-LD and iCalendar files.
func sanitise(events []model.Event) {
	dropped := 0
	safeURL := func(raw string, allowMailto bool) string {
		u := textclean.SafeURL(raw, allowMailto)
		if u == "" && strings.TrimSpace(raw) != "" {
			dropped++
		}
		return u
	}
	for i := range events {
		e := &events[i]
		e.ID = textclean.SingleLine(e.ID)
		e.Title = textclean.SingleLine(e.Title)
		e.Description = textclean.MultiLine(e.Description)
		e.Category = textclean.SingleLine(e.Category)
		for j := range e.Categories {
			e.Categories[j] = textclean.SingleLine(e.Categories[j])
		}
		e.StartTime = textclean.SingleLine(e.StartTime)
		e.EndTime = textclean.SingleLine(e.EndTime)
		e.Location.Name = textclean.SingleLine(e.Location.Name)
		e.Location.Address = textclean.SingleLine(e.Location.Address)
		e.Organizer = textclean.SingleLine(e.Organizer)
		e.Place = textclean.SingleLine(e.Place)
		e.URL = safeURL(e.URL, true)
		e.Image = safeURL(e.Image, false)
	}
	if dropped > 0 {
		log.Printf("dropping %d event link(s) or image(s) that are not plain http(s) URLs", dropped)
	}
}

var dateRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// validAlias matches ids usable as link anchor and file name (the same
// rule as the static event pages, app.validPageID).
var validAlias = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,150}$`)

func looksLikeDate(s string) bool {
	return dateRe.MatchString(s)
}

// Dedupe merges events sharing the same (source name, source id), keeping
// whichever copy has the most recent LastSeen. Order of first appearance is
// preserved for events that don't collide.
func Dedupe(events []model.Event) []model.Event {
	latest := make(map[string]model.Event, len(events))
	order := make([]string, 0, len(events))
	for _, e := range events {
		key := e.Source.Name + "|" + e.Source.SourceID
		existing, ok := latest[key]
		if !ok {
			order = append(order, key)
			latest[key] = e
			continue
		}
		if e.LastSeen.After(existing.LastSeen) {
			latest[key] = e
		}
	}
	result := make([]model.Event, 0, len(order))
	for _, key := range order {
		result = append(result, latest[key])
	}
	return result
}

// SortEvents orders events by date/startTime (then title) so re-runs with
// unchanged data produce a byte-identical file and clean git diffs.
func SortEvents(events []model.Event) {
	sort.Slice(events, func(i, j int) bool {
		a, b := events[i], events[j]
		if a.Date != b.Date {
			return a.Date < b.Date
		}
		if a.StartTime != b.StartTime {
			return a.StartTime < b.StartTime
		}
		if a.Title != b.Title {
			return a.Title < b.Title
		}
		if a.Source.Name != b.Source.Name {
			return a.Source.Name < b.Source.Name
		}
		return a.Source.SourceID < b.Source.SourceID
	})
}

// Options are the instance settings Write needs.
type Options struct {
	// BaseURL (instance.json "baseUrl") is the fallback link for events
	// whose source provides none: the instance site itself, anchored to
	// the event id. Empty leaves such events without a URL.
	BaseURL string
	// Priority (source name -> "priority" from its source file, higher
	// wins) decides which source's version is kept when the same event
	// arrives from several sources (see MergeAcrossSources).
	Priority map[string]int
	// FuzzyMerge (instance.json "fuzzyMerge") also merges events whose
	// titles are worded differently (see fuzzyMerge).
	FuzzyMerge bool
	// Previous are the events of the last run (LoadPrevious). Their ids
	// stay valid as aliases of the events that continue them (see
	// keepPreviousIDs).
	Previous []model.Event
}

// Write is WriteWith without the fuzzy merge.
func Write(path string, events []model.Event, baseURL string, priority map[string]int) ([]model.Event, error) {
	return WriteWith(path, events, Options{BaseURL: baseURL, Priority: priority})
}

// WriteWith cleans the events (see sanitise), assigns stable ids, validates, dedupes, sorts and writes events as
// pretty JSON to path. Parent directories are created as needed. It returns
// the final, validated/deduped/sorted event list - the same one written to
// path - so callers can feed the exact same set into WriteCategories
// instead of a stale pre-validation copy (see cmd/fetch/main.go).
//
// It refuses to write an empty event list: a source outage, a not-yet-
// implemented All() (see sources.All), or every event failing validation
// should never wipe out the last known good data/events.json. Callers
// should check for this case (see cmd/fetch/main.go) and skip the write
// entirely rather than treating it as an error.
func WriteWith(path string, events []model.Event, opts Options) ([]model.Event, error) {
	baseURL, priority := opts.BaseURL, opts.Priority
	sanitise(events)
	for i := range events {
		// Sources without their own ids (html pages, feeds without guid):
		// derive one from what identifies the event, so Dedupe doesn't
		// collapse all of them into one.
		if events[i].Source.SourceID == "" {
			e := events[i]
			events[i].Source.SourceID = strings.Join([]string{e.Date, e.StartTime, e.Title, e.Location.Name}, "|")
		}
	}

	events = validate(events)
	if len(events) == 0 {
		return nil, fmt.Errorf("refusing to write %s: zero valid events (would overwrite existing data)", path)
	}

	events = Dedupe(events)                       // same source, same item
	events = MergeAcrossSources(events, priority) // same event, several sources
	if opts.FuzzyMerge {
		events = fuzzyMerge(events, priority) // same event, worded differently
	}
	SortEvents(events)

	// Public ids from the source-independent match key (see EventID);
	// assigned after sorting so the suffix for genuinely different events
	// with the same key (e.g. same title, same time, two rooms of one
	// venue) is deterministic.
	used := map[string]int{}
	for i := range events {
		e := &events[i]
		if e.ID == "" { // inbox files may set an explicit id
			e.ID = EventID(MatchKey(*e), e.Title)
		}
		if n := used[e.ID]; n > 0 {
			used[e.ID]++
			e.ID = fmt.Sprintf("%s-%d", e.ID, n+1)
		} else {
			used[e.ID] = 1
		}
		e.SourceName = e.Source.Name
		if e.URL == "" && baseURL != "" {
			e.URL = strings.TrimRight(baseURL, "/") + "/#" + e.ID
		}
	}

	keepPreviousIDs(events, opts.Previous)
	cleanAliases(events)

	out := Output{
		Format:      Format,
		GeneratedAt: time.Now().UTC(),
		Events:      events,
	}

	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal events: %w", err)
	}

	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create output dir %s: %w", dir, err)
		}
	}

	if err := atomicfile.WriteFile(path, append(data, '\n'), 0o644); err != nil {
		return nil, fmt.Errorf("write %s: %w", path, err)
	}
	return events, nil
}

// WriteCategories writes the category->pictogram translation for events to
// path (see internal/categories.Config.Build). This is the backend's half
// of a one-way interface: the frontend only ever reads this file to render
// the category filter menu and event-card icons, never the other way
// around - see https://docs.openlitfass.org/?page=categories.
//
// cfg is the loaded <instance>/categories.json (see categories.Load,
// called once in cmd/fetch/main.go) - the hand-edited registry this
// generated file is built from.
//
// Pass Write's returned event list here, not the raw pre-validation one, so
// data/categories.json reflects exactly what's in data/events.json.
func WriteCategories(path string, cfg categories.Config, events []model.Event) error {
	out := CategoriesOutput{
		GeneratedAt: time.Now().UTC(),
		Categories:  cfg.Build(events),
	}

	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal categories: %w", err)
	}

	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create output dir %s: %w", dir, err)
		}
	}

	if err := atomicfile.WriteFile(path, append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// SourceInfo is one row of data/sources.json: the public, human-readable
// view of a configured source for the frontend's "Über" page and the
// "Quelle: ..." line in the event detail. Deliberately no feed URLs or
// error messages - those stay in the source files (see config.SourceStatus).
type SourceInfo struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	Homepage    string `json:"homepage,omitempty"`
	LastSuccess string `json:"lastSuccess,omitempty"`
}

// SourcesOutput is the top-level shape of data/sources.json.
type SourcesOutput struct {
	GeneratedAt time.Time    `json:"generatedAt"`
	Sources     []SourceInfo `json:"sources"`
}

// WriteSources writes data/sources.json.
func WriteSources(path string, sources []SourceInfo) error {
	out := SourcesOutput{GeneratedAt: time.Now().UTC(), Sources: sources}
	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal sources: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create output dir: %w", err)
	}
	if err := atomicfile.WriteFile(path, append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// cleanAliases keeps the aliases that can lead to their event: sorted,
// without duplicates and without ids that are an event's own id (which
// wins) or not usable in a link or file name.
func cleanAliases(events []model.Event) {
	primary := make(map[string]bool, len(events))
	for _, e := range events {
		primary[e.ID] = true
	}
	claimed := map[string]bool{}
	for i := range events {
		e := &events[i]
		var keep []string
		for _, a := range e.Aliases {
			a = textclean.SingleLine(a)
			if primary[a] || claimed[a] || !validAlias.MatchString(a) {
				continue
			}
			claimed[a] = true
			keep = append(keep, a)
		}
		sort.Strings(keep)
		e.Aliases = keep
	}
}

// keepPreviousIDs adds to each event the id and aliases of the event it
// continues from the previous run (prev, data/events.json), so that no id
// once published for an upcoming event goes missing when the winner of a
// fuzzy merge changes - for instance because the winning source no longer
// lists the event. An event continues a previous one on the same date when
// its id or one of its aliases was that one's id or one of its aliases.
// Aliases live as long as their event; cleanAliases drops those that have
// become another event's own id.
func keepPreviousIDs(events, prev []model.Event) {
	if len(prev) == 0 {
		return
	}
	byID := map[string][]int{}
	for i, p := range prev {
		for _, id := range append([]string{p.ID}, p.Aliases...) {
			if id != "" {
				k := p.Date + "|" + id
				byID[k] = append(byID[k], i)
			}
		}
	}
	for i := range events {
		e := &events[i]
		seen := map[int]bool{}
		var add []string
		for _, id := range append([]string{e.ID}, e.Aliases...) {
			for _, j := range byID[e.Date+"|"+id] {
				if seen[j] {
					continue
				}
				seen[j] = true
				add = append(add, prev[j].ID)
				add = append(add, prev[j].Aliases...)
			}
		}
		e.Aliases = append(e.Aliases, add...)
	}
}
