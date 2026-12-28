// Package config loads <instance>/sources/*.json — one file per event
// source, declaring where to fetch it and how to map its fields onto
// model.Event. Adding, editing or removing a source touches exactly one
// file, which keeps git history/diffs/merges clean.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"openlitfass/backend/internal/mapping"
)

// Source declares one event source. See
// <instance>/sources/*.example.json for fully worked RSS and JSON
// examples, and https://docs.openlitfass.org/?page=field-mapping for the mapping syntax.
type Source struct {
	// Name is a short, stable identifier (Event.Source.Name, stable id
	// derivation, log lines). Optional: defaults to the filename (without
	// .json) if omitted, so the file itself can be the single source of
	// truth for identity.
	Name string `json:"name,omitempty"`
	// Label is the human-readable source name shown in the frontend (event
	// detail "Source: ...", page about the site). Optional: defaults to Name.
	Label string `json:"label,omitempty"`
	// Homepage is the public website of the source (not the feed URL),
	// linked from the frontend's source list. Optional.
	Homepage string `json:"homepage,omitempty"`
	// Priority decides which source's version of an event is shown when
	// the same event arrives from several sources (higher wins, default 0).
	// Give a venue's own source a higher value than an aggregator calendar.
	Priority int `json:"priority,omitempty"`
	// Preset names a source preset shipped with the core (see Presets):
	// its config is the base, every field of this file overrides it.
	// Params fills the preset's {name} placeholders.
	Preset string            `json:"preset,omitempty"`
	Params map[string]string `json:"params,omitempty"`
	// Type selects the fetcher: "rss", "json", "ical" (see
	// internal/sources/ical.go), "wcs" (WordPress "Weekly
	// Class Schedule" plugin by CurlyThemes — see internal/sources/wcs.go)
	// or "openlitfass" (another openLitfass instance, see
	// internal/sources/instance_source.go).
	Type string `json:"type,omitempty"`
	// URL is the feed/API endpoint to fetch. For "wcs" this is the site's
	// base URL (e.g. "https://stadtteilzentrum.example"), not the ajax endpoint itself;
	// for "openlitfass" the other instance's site (e.g.
	// "https://termine.musterstadt.example").
	URL string `json:"url,omitempty"`
	// Disabled skips this source entirely (no fetch attempt, no status
	// update) without deleting or renaming the file - useful when a source
	// is temporarily broken or a venue is on hiatus.
	Disabled bool `json:"disabled,omitempty"`
	// ItemsPath (JSON sources only) is a dot-path to the array of items
	// within the decoded response, e.g. "data.items". Empty means the
	// top-level response is itself the array.
	ItemsPath string `json:"itemsPath,omitempty"`
	// NextPath (JSON sources only) is a dot-path to the URL of the next
	// page in the response (e.g. "next_rest_url" for WordPress "The Events
	// Calendar"). Pages are followed until it's empty, MaxPages is reached,
	// or a whole page lies beyond the DaysAhead window.
	NextPath string `json:"nextPath,omitempty"`
	// MaxPages caps pagination (default 10) so a misbehaving API can't
	// make a run loop forever.
	MaxPages int `json:"maxPages,omitempty"`
	// Steps run before the main request and collect variables from other
	// pages (see Step), e.g. the event ids a widget page lists before its
	// entries are loaded from a second endpoint. Works for every type that
	// fetches URL; see https://docs.openlitfass.org/?page=source-types#steps.
	Steps []Step `json:"steps,omitempty"`
	// ForEach repeats the main request for the values of a collected
	// variable or for every month of the daysAhead window (see ForEach).
	// The events of all requests are combined, repeats dropped.
	ForEach *ForEach `json:"forEach,omitempty"`
	// MaxRequests caps the main requests ForEach makes in one run
	// (default 20); the remaining values are skipped with a log line.
	MaxRequests int `json:"maxRequests,omitempty"`
	// TimeoutSeconds overrides the per-source time limit of 20 seconds,
	// for endpoints that render slowly (at most 180; the whole run has
	// instance.json fetchTimeoutMinutes). With RequestDelaySeconds set on a
	// source with steps or forEach it limits each request instead of the
	// whole source.
	TimeoutSeconds int `json:"timeoutSeconds,omitempty"`
	// RequestDelaySeconds is the minimum time between the starts of two
	// requests of a source with steps or forEach, e.g. to honour a
	// robots.txt Crawl-delay; a request that took longer is followed
	// without extra wait. Such a source is fetched after all others and
	// may use what is left of the run's time limit.
	RequestDelaySeconds int `json:"requestDelaySeconds,omitempty"`
	// ItemSelector ("html" sources only) is the CSS selector of one event
	// container on the page, e.g. "#jevents_body .schatten".
	ItemSelector string `json:"itemSelector,omitempty"`
	// SectionSelector ("html" sources only, optional) finds headings that
	// group the items without containing them, e.g. a date heading followed
	// by sibling entries ("<h3>Samstag, 21.11.2026</h3><div class=entry>…").
	// Each item gets the text of the last such heading before it (document
	// order) as the value "section", usable in mapping like an extract name.
	SectionSelector string `json:"sectionSelector,omitempty"`
	// Extract ("html" sources only) names the values pulled out of each
	// item; the mapping block then refers to these names as paths. See
	// ExtractRule and https://docs.openlitfass.org/?page=source-types#html.
	Extract map[string]ExtractRule `json:"extract,omitempty"`
	// Mapping declares how to translate one item into a model.Event. Only
	// used by "rss"/"json" sources. Pointer + omitempty so "wcs" sources
	// (which don't use it) don't get a large empty "mapping" block written
	// back into their file every time RecordAttempt runs.
	Mapping *mapping.Rules `json:"mapping,omitempty"`

	// The two fields below apply uniformly to every source type ("rss",
	// "json", "wcs", ...) — enforced by withCommonFilters in
	// internal/sources/filter.go, wrapped around every source built in
	// All(). Already-past events are always dropped regardless of these
	// settings; that part isn't configurable.

	// DaysAhead, if set, drops events further out than today+N days
	// (instance timezone). Unset/0 takes the instance's "daysAhead" (see
	// sources.Run.DaysAhead); without one = no window filter (rss/json keep whatever
	// the feed/API returns). "wcs" sources additionally use this to build
	// an efficient request window (defaulting to 30 there if unset) rather
	// than fetching everything and filtering client-side.
	DaysAhead int `json:"daysAhead,omitempty"`
	// DefaultDuration is how long, in minutes, an event with a start time and
	// neither an end nor a duration is taken to last. Unset/0 takes the
	// instance's "defaultDuration"; see model.Event.AssumeDuration.
	DefaultDuration int `json:"defaultDuration,omitempty"`
	// DurationStep is what those durations are rounded up to, in minutes (0 =
	// not rounded). Unset takes the instance's "durationStep".
	DurationStep *int `json:"durationStep,omitempty"`
	// DurationExtra is added, in minutes, to the durations read from this
	// source (mapping "duration") before rounding, not to a default. Unset
	// takes the instance's "durationExtra".
	DurationExtra *int `json:"durationExtra,omitempty"`
	// ShowEstimatedEnd shows the start plus the duration as the end of events
	// without one. Unset takes the instance's "showEstimatedEnd".
	ShowEstimatedEnd *bool `json:"showEstimatedEnd,omitempty"`
	// Categories, if set, keeps only events whose main Category (after
	// CategoryMap) is in this list. Unset/empty = no category allowlist.
	//
	// Deprecated: use CategoryFilter; logged when set.
	Categories []string `json:"categories,omitempty"`
	// CategorySeparator splits the source's category value into several
	// categories, e.g. ", " for "Ausstellung, Führungen & Touren". Empty =
	// one category per event.
	CategorySeparator string `json:"categorySeparator,omitempty"`
	// CategoryFilter decides by the source's own category names whether an
	// event is taken and which of its categories it keeps (see
	// CategoryFilter).
	CategoryFilter *CategoryFilter `json:"categoryFilter,omitempty"`
	// CategoryAttributes sets event attributes from the source's own
	// category names, e.g. {"Kinder": {"familyFriendly": true}}. Matched
	// case-insensitively, before CategoryFilter.Include/Exclude; adds to the
	// attributes of the instance categories in categories.json.
	CategoryAttributes map[string]CategoryAttributes `json:"categoryAttributes,omitempty"`
	// Include keeps only events where at least one rule matches, Exclude
	// drops events where any rule matches - e.g. to take from a source
	// only what happens in the neighbourhood:
	// "include": [{"field": "location", "regex": "(?i)musterstadt|99999"}].
	// Fields: title, location (name and address), organizer, description
	// and (deprecated, use CategoryFilter) category, the main category.
	// Applied after category mapping.
	Include []MatchRule `json:"include,omitempty"`
	Exclude []MatchRule `json:"exclude,omitempty"`
	// Area keeps only events within a circle around a point, e.g.
	// "area": {"lat": 52.55, "lng": 13.47, "radiusKm": 2}. An event's
	// coordinates are its own location.lat/lng, else those of its place in
	// places.json; events without coordinates are dropped. Applied after
	// Include/Exclude, by the fetch run (it needs places.json).
	Area *Area `json:"area,omitempty"`

	// The fields below apply to "wcs" and "ical" sources (WCSTypeIDs: wcs
	// only; CategoryMap: every type).

	// WCSTypeIDs filters by the plugin's "wcs_type" taxonomy term IDs at
	// request time (not a post-filter like Categories above — this changes
	// what the remote endpoint returns in the first place).
	// Important: WCS sites are commonly set up from a plugin demo/template
	// and can still carry unrelated demo classes (dance/gym/school sample
	// data) with no bearing on the real venue — always set this explicitly
	// rather than leaving it empty. Find the IDs by opening the site's own
	// calendar in a browser, checking the network request its widget makes
	// to admin-ajax.php?action=wcs_get_events_json, and reading off the
	// content[wcs_type][] values used there.
	WCSTypeIDs []int `json:"wcsTypeIds,omitempty"`
	// Organizer is used for every event (wcs: the plugin's API doesn't
	// expose one; ical: when an event has no ORGANIZER;CN).
	Organizer string `json:"organizer,omitempty"`
	// LocationDefault is "Venue, Street 1, 12345 City". wcs: used for every
	// event - the venue becomes location.name, the full string the address,
	// with a "wcs_room" term inserted after the venue. ical: used as name
	// when an event has no LOCATION.
	LocationDefault string `json:"locationDefault,omitempty"`
	// ICalUTCAs ("ical" sources only) is for exporters that write local
	// times as UTC ("...Z") without converting them properly: "+01:00"
	// means the exporter always subtracted one hour, so the times are read
	// as UTC+1 wall-clock times in the calendar's timezone (summer events
	// would otherwise be an hour late); "local" means the "Z" is simply
	// wrong. Unset = trust the UTC times.
	ICalUTCAs string `json:"icalUTCAs,omitempty"`
	// CategoryMap translates the source's own category names to the
	// instance's vocabulary (see <instance>/categories.json), e.g.
	// {"Kino": "Kultur", "Kurs": "Kultur"}, so events get an icon instead
	// of showing up as an unknown category. Works for every source type
	// (applied in withCommonFilters to each category, keys matched
	// case-insensitively, after CategoryFilter and before the Categories
	// allowlist). For "wcs" sources the keys can also
	// be wcs_type slugs (matched against the slug first, see wcs.go).
	// Unmapped values are kept as-is.
	CategoryMap map[string]string `json:"categoryMap,omitempty"`
	// CategoryRules sets the category from other fields, for sources that
	// file very different events under one coarse category ("Extra"): an
	// ordered list, the first matching rule wins, no match leaves the
	// category unchanged. Same fields as Include/Exclude; a "category" rule
	// sees the value after CategoryMap. Applied after CategoryMap and before
	// the Categories allowlist and Include/Exclude, so those see the final
	// category. Invalid rules are logged and skipped.
	CategoryRules []CategoryRule `json:"categoryRules,omitempty"`
	// FamilyFriendly is applied to every event this source produces (see
	// model.Event.FamilyFriendly) - a per-event signal isn't available from
	// the wcs API, but for a source that IS a family/parenting venue this is
	// a verified fact about the source itself, not a guess. Leave unset
	// (false) for sources where family-friendliness varies event to event.
	FamilyFriendly bool `json:"familyFriendly,omitempty"`
	// Place links every event of this source to one place of
	// <instance>/places.json: its id or one of its refs. For sources with a
	// single venue; events that carry their own reference (mapping
	// "placeRef") keep it. Applied in withCommonFilters.
	Place string `json:"place,omitempty"`
	// Hours are the opening hours of the source's venue in OpenStreetMap
	// opening_hours syntax (see openinghours.Parse). An event over several
	// days is split into its opening days, with that day's hours; the hours
	// of the event (mapping "hours") and of its place go first.
	Hours string `json:"hours,omitempty"`
	// Images keeps the event images this source provides (mapping "image",
	// iCal IMAGE/ATTACH). Off by default because the licence of such images
	// varies; turn it on only where the source allows the use. The image is
	// never copied, only referenced by its URL. Applied in withCommonFilters.
	Images bool `json:"images,omitempty"`
	// IgnoreRobots skips the robots.txt check for this source's requests.
	// Only for publishers who have allowed openLitfass to fetch despite
	// their robots.txt.
	IgnoreRobots bool `json:"ignoreRobots,omitempty"`
	// IgnoreTdm skips the TDM reservation check (TDMRep tdmrep.json,
	// tdm-reservation header and meta tag). Only with the publisher's
	// permission.
	IgnoreTdm bool `json:"ignoreTdm,omitempty"`
	// IgnoreNoindex skips the noindex/none/noarchive check (X-Robots-Tag
	// header, robots meta tag). Only with the publisher's permission.
	IgnoreNoindex bool `json:"ignoreNoindex,omitempty"`
	// Permission records why this source may be used: a licence, or who
	// allowed it and when (e.g. for an ignore* override or the credentials
	// of AuthEnv). Documentation only; the code does not read it.
	Permission string `json:"permission,omitempty"`
	// AuthEnv names the environment variable holding the credentials the
	// publisher granted for this source: "basic:<user>:<password>" or
	// "bearer:<token>". Only the name is configured here - source files
	// are public. The name must start with AuthEnvPrefix, and the source's
	// url must use https (see ValidateAuthEnv).
	AuthEnv string `json:"authEnv,omitempty"`

	// Language is the language of what the source delivers, a tag such as
	// "en" or "de-AT". Empty: that of the content of the instance
	// (instance.json "contentLanguage").
	Language string `json:"language,omitempty"`
	// Translations say where and how the texts of the events are found in
	// the other languages, by language ("en"). Only the languages the site
	// offers (instance.json "language" and "languages") are fetched, each with
	// requests of its own after those of the source; see
	// sources.withTranslations.
	Translations map[string]Translation `json:"translations,omitempty"`
	// Translated is the source as it is read per language of Translations,
	// set by the loader.
	Translated map[string]Source `json:"-"`

	// Status is maintained by the pipeline itself (see RecordAttempt) - not
	// something you write by hand. Absent until the first fetch attempt.
	Status *SourceStatus `json:"status,omitempty"`

	// Path is the file this config was loaded from. Not part of the JSON -
	// set by Load, used by internal/sources to call RecordAttempt after a
	// fetch so status lands back in the right file.
	Path string `json:"-"`
}

// SkippedFile is a source file that LoadDir could not use: unreadable,
// empty or invalid.
type SkippedFile struct {
	// Name is the file name without ".json", the name the source is
	// assumed to have. A source whose "name" field differs from its file
	// name cannot be recognised by it.
	Name string
	Path string
	Err  error
}

// Loaded is the result of LoadDir.
type Loaded struct {
	Configs []Source
	// Skipped lists the source files that could not be used, by file name.
	Skipped []SkippedFile
	// Missing says the directory does not exist.
	Missing bool
}

// Load returns the usable source configs of dir, see LoadDir.
func Load(dir string) ([]Source, error) {
	l, err := LoadDir(dir)
	return l.Configs, err
}

// LoadDir reads every *.json file directly inside dir — one source per
// file (see <instance>/sources/) — and returns their parsed Source values,
// ordered by filename for deterministic runs.
//
// Files ending in ".example.json" are skipped: they're copy-paste templates,
// not live sources. A missing directory is treated as zero configured
// sources rather than an error (Missing is set), so the repo works before
// any source file has been added.
//
// A single unreadable, empty or malformed source file is reported in
// Skipped rather than failing the whole load — one typo in one file
// shouldn't take every other, perfectly valid source down with it. LoadDir
// only returns an error if the directory itself can't be listed. It logs
// nothing: the fetch run reports skipped files once (sources.All), the
// other readers of the source files would only repeat it.
func LoadDir(dir string) (Loaded, error) {
	var l Loaded
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		l.Missing = true
		return l, nil
	}
	if err != nil {
		return l, fmt.Errorf("read %s: %w", dir, err)
	}

	var names []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasSuffix(name, ".json") || strings.HasSuffix(name, ".example.json") {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)

	l.Configs = make([]Source, 0, len(names))
	for _, name := range names {
		path := filepath.Join(dir, name)
		fileName := strings.TrimSuffix(name, ".json")
		c, err := loadFile(path)
		if err != nil {
			l.Skipped = append(l.Skipped, SkippedFile{Name: fileName, Path: path, Err: err})
			continue
		}
		if c.Name == "" {
			c.Name = fileName
		}
		c.Path = path
		l.Configs = append(l.Configs, c)
	}
	return l, nil
}

// ErrEmptyFile is the error of an empty source file. Such a file is almost
// always one that a crash cut off mid-write, not an intentional state.
var ErrEmptyFile = errors.New("file is empty, restore it from a backup or from git")

// loadFile reads and parses one source file.
func loadFile(path string) (Source, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Source{}, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return Source{}, ErrEmptyFile
	}
	return parseSource(data)
}
