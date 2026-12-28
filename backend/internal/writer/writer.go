// Package writer turns collected events into the deterministic JSON files
// the frontend fetches at runtime: data/events.json (the events
// themselves) and data/categories.json (the category->pictogram
// translation, see internal/categories).
package writer

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"openlitfass/backend/internal/atomicfile"
	"openlitfass/backend/internal/categories"
	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/merge"
	"openlitfass/backend/internal/model"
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
	// DefaultDuration is the duration in minutes taken for an event of a
	// source without an end; nil or 0 is none (model.Event.AssumeDuration).
	DefaultDuration func(source string) int
	// DurationStep is what the durations of a source are rounded up to, 0 for
	// no rounding; nil is model.DurationStep for all.
	DurationStep func(source string) int
	// ShowEstimatedEnd says whether the site shows the estimated end of the
	// events of a source; nil is never.
	ShowEstimatedEnd func(source string) bool
	// BaseURL (instance.json "baseUrl") is the fallback link for events
	// whose source provides none: the instance site itself, anchored to
	// the event id. Empty leaves such events without a URL.
	BaseURL string
	// Priority (source name -> "priority" from its source file, higher
	// wins) decides which source's version is kept when the same event
	// arrives from several sources (see merge.AcrossSources).
	Priority map[string]int
	// FuzzyMerge (instance.json "fuzzyMerge") also merges events whose
	// titles are worded differently (see merge.Fuzzy).
	FuzzyMerge bool
	// Categories is the instance's category registry: after the merges, events
	// still without a category get its fallback (see
	// categories.Config.AssignFallback). The zero value assigns nothing.
	Categories categories.Config
	// Previous are the events of the last run (LoadPrevious). Their ids
	// stay valid as aliases of the events that continue them (see
	// merge.KeepPreviousIDs).
	Previous []model.Event
	// Locate, if set, gets the events after the merges, to add coordinates
	// (location.lat/lng) to those without.
	Locate func([]model.Event)
	// FailedTranslations are the languages per source that failed this run:
	// their events keep the translation they have in Previous.
	FailedTranslations map[string][]string
	// ContentLanguage is the language of the content of the instance: events
	// in it are written without one.
	ContentLanguage string
	// GeneratedAt is the "generatedAt" stamp of the file; zero means
	// time.Now().
	GeneratedAt time.Time
	// Log receives the lines on dropped events and links; nil: not logged.
	Log *slog.Logger
}

// WriteWith cleans the events (see sanitise), assigns stable ids, validates, dedupes, sorts and writes events as
// pretty JSON to path. Parent directories are created as needed. It returns
// the final, validated/deduped/sorted event list - the same one written to
// path - so callers can feed the exact same set into WriteCategories
// instead of a stale pre-validation copy (see internal/app).
//
// It refuses to write an empty event list: a source outage, a not-yet-
// implemented All() (see sources.All), or every event failing validation
// should never wipe out the last known good data/events.json. Callers
// should check for this case (see internal/app) and skip the write
// entirely rather than treating it as an error.
func WriteWith(path string, events []model.Event, opts Options) ([]model.Event, error) {
	baseURL, priority := opts.BaseURL, opts.Priority
	log := logging.OrDiscard(opts.Log)
	sanitise(events, log)
	fillSourceIDs(events)

	events = validate(events, log)
	if len(events) == 0 {
		return nil, fmt.Errorf("refusing to write %s: zero valid events (would overwrite existing data)", path)
	}

	events = mergeAll(events, priority, opts.FuzzyMerge)
	opts.Categories.AssignFallback(events)
	assumeDurations(events, opts.DefaultDuration, opts.DurationStep)
	for i := range events {
		events[i].ShowEstimatedEnd = events[i].AssumedDuration > 0 && opts.ShowEstimatedEnd != nil && opts.ShowEstimatedEnd(events[i].Source.Name)
	}
	if opts.Locate != nil {
		opts.Locate(events)
	}
	SortEvents(events)
	assignIDs(events, baseURL)
	merge.KeepPreviousIDs(events, opts.Previous)
	merge.CleanAliases(events)
	keepTranslations(events, opts.Previous, opts.FailedTranslations)

	leaveOutLanguage(events, opts.ContentLanguage)

	out := Output{
		Format:      Format,
		GeneratedAt: generatedAt(opts.GeneratedAt),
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

// assumeDurations runs after the merge, so that a duration read from any of
// the sources wins over a default. fallback and step may be nil.
func assumeDurations(events []model.Event, fallback, step func(source string) int) {
	for i := range events {
		minutes := 0
		if fallback != nil {
			minutes = fallback(events[i].Source.Name)
		}
		rounding := model.DurationStep
		if step != nil {
			rounding = step(events[i].Source.Name)
		}
		events[i].AssumeDuration(minutes, rounding)
	}
}

// leaveOutLanguage empties the language of the events in that of the content.
func leaveOutLanguage(events []model.Event, content string) {
	for i := range events {
		if strings.EqualFold(events[i].Language, content) {
			events[i].Language = ""
		}
	}
}

// assignIDs sets the public id, the source name and the fallback link of the
// sorted events.
func assignIDs(events []model.Event, baseURL string) {
	// Public ids from the source-independent match key (see merge.EventID);
	// assigned after sorting so the suffix for genuinely different events
	// with the same key (e.g. same title, same time, two rooms of one
	// venue) is deterministic.
	used := map[string]int{}
	for i := range events {
		e := &events[i]
		if e.ID == "" { // set already: inbox events (from the file name) and carried-over ones
			e.ID = merge.EventID(merge.MatchKey(*e), e.Title)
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
}

// fillSourceIDs derives an id for events of sources without their own ids (html
// pages, feeds without guid) from what identifies the event, so merge.Dedupe
// doesn't collapse all of them into one.
func fillSourceIDs(events []model.Event) {
	for i := range events {
		if e := &events[i]; e.Source.SourceID == "" {
			e.Source.SourceID = strings.Join([]string{e.Date, e.StartTime, e.Title, e.Location.Name}, "|")
		}
	}
}

// mergeAll joins the repeats within a source and the same event from several
// sources, with fuzzy also if it is worded differently.
func mergeAll(events []model.Event, priority map[string]int, fuzzy bool) []model.Event {
	events = merge.Dedupe(events)                  // same source, same item
	events = merge.AcrossSources(events, priority) // same event, several sources
	if fuzzy {
		events = merge.Fuzzy(events, priority) // same event, worded differently
	}
	return events
}

// WriteCategories writes the category->pictogram translation for events to
// path (see internal/categories.Config.Build). This is the backend's half
// of a one-way interface: the frontend only ever reads this file to render
// the category filter menu and event-card icons, never the other way
// around - see https://docs.openlitfass.org/?page=categories.
//
// cfg is the loaded <instance>/categories.json (see categories.Load,
// called once in internal/app) - the hand-edited registry this
// generated file is built from.
//
// Pass WriteWith's returned event list here, not the raw pre-validation one, so
// data/categories.json reflects exactly what's in data/events.json.
// generated is its "generatedAt" stamp.
func WriteCategories(path string, cfg categories.Config, events []model.Event, generated time.Time, l *slog.Logger) error {
	out := CategoriesOutput{
		GeneratedAt: generated.UTC(),
		Categories:  cfg.Build(events, l),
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

// WriteSources writes data/sources.json, stamped with generated.
func WriteSources(path string, sources []SourceInfo, generated time.Time) error {
	out := SourcesOutput{GeneratedAt: generated.UTC(), Sources: sources}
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

// generatedAt is t in UTC, or the current time if t is zero.
func generatedAt(t time.Time) time.Time {
	if t.IsZero() {
		t = time.Now()
	}
	return t.UTC()
}
