// Package sources contains one fetcher per event source (iCal feed, venue
// website, API, ...). Each fetcher normalizes its data into model.Event.
package sources

import (
	"context"
	"log"
	"os"
	"time"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/httpfetch"
	"openlitfass/backend/internal/model"
)

// Source is implemented by every event source.
type Source interface {
	// Name is a short, stable identifier used in Event.Source.Name and logs.
	Name() string
	// Fetch retrieves and normalizes events from this source. It should
	// return an error rather than partial/invalid data; the caller logs the
	// error and continues with the remaining sources.
	Fetch(ctx context.Context) ([]model.Event, error)
}

// Run is what the sources of one fetch run share. Every source built
// from it fetches through Client, works with Clock (the instance timezone
// and clock) and contributes at most MaxEvents events; values below 1
// select DefaultMaxEventsPerSource. Client is required by the sources
// that fetch over HTTP.
//
// Nothing in the package is shared between runs: build the sources of
// each run with that run's Run, and sources of concurrent runs stay
// apart.
type Run struct {
	Client    *httpfetch.Client
	Clock     model.Clock
	MaxEvents int
	// Status, when set, receives the status each source wrote back into its
	// file.
	Status *StatusLog
	// InstanceDir is the instance directory; a credentials file (authEnv
	// with _FILE) must not lie inside it. Empty skips that check.
	InstanceDir string
}

// Load reads the source files of sourcesDir (<instance>/sources/) once for a
// run and logs what is wrong with them, once: a missing directory is a
// warning, as it may be a wrongly mounted instance directory; a directory
// that can't be listed and a source file that can't be loaded (unreadable,
// empty, invalid) are errors. Both are also returned in Unloaded, so the
// caller keeps the events of those sources of the previous run instead of
// letting them vanish.
func Load(sourcesDir string) (config.Loaded, Unloaded) {
	var unloaded Unloaded
	loaded, err := config.LoadDir(sourcesDir)
	switch {
	case err != nil:
		log.Printf("error: sources directory %s cannot be listed, no source is fetched this run and the sources of the previous run keep their events: %v", sourcesDir, err)
		unloaded.DirErr = err
	case loaded.Missing:
		log.Printf("warning: sources directory %s does not exist, no source is fetched", sourcesDir)
	}
	for _, s := range loaded.Skipped {
		log.Printf("error: source %q skipped, its file %s cannot be loaded, it keeps its events of the previous run: %v", s.Name, s.Path, s.Err)
	}
	unloaded.Files = loaded.Skipped
	return loaded, unloaded
}

// All builds one Source per config of loaded (see Load), plus the inbox -
// adding an RSS or JSON source is adding one file to <instance>/sources/,
// no Go code needed. See <instance>/sources/*.example.json and
// https://docs.openlitfass.org/?page=sources.
//
// No configured sources, a missing or empty sources directory included,
// yields only the inbox.
//
// A source with "disabled": true in its config file is skipped entirely -
// no fetch attempt, no status write - so a broken or paused source can be
// turned off by editing one field instead of deleting or renaming the file.
//
// Every other source is wrapped, regardless of type, so an individual
// source misbehaving can never take the whole run down or silently return
// nonsense data, and so a broken source is visible without reading CI logs:
//   - withCommonFilters: daysAhead/categories, always drops past events
//     (filter.go)
//   - withLimits: at most run.MaxEvents events, no over-long fields
//     (limits.go, which also lists the limits the fetchers check
//     themselves)
//   - withTimeout: a bounded per-source deadline so one slow endpoint can't
//     starve the others of the run's shared time budget (safety.go).
//     Sources that pace their requests (requestDelaySeconds) get a limit
//     per request instead and are returned last, after the inbox, so they
//     only use time the other sources didn't need.
//   - withPanicRecovery: a panic inside one source becomes a logged error
//     for that source instead of crashing the process and losing every
//     other source's already-fetched results (safety.go)
//   - withHostTimeouts: once a source of a host ran into its time limit,
//     the host's further sources fail at once for the rest of the run
//     (lanes.go)
//   - withStatusTracking: writes lastAttempt/lastSuccess/lastError back into
//     the source's own config file after every attempt (status.go)
//   - withLane: the host lane FetchAll runs the source in (lanes.go)
//
// Every request goes through run.Client (httpfetch.Client): it sends the
// openLitfass User-Agent, honours robots.txt (unless the source sets
// "ignoreRobots", withIgnoreRobots) and the opt-outs of package httpfetch - TDM
// reservations ("ignoreTdm"), noindex/noarchive ("ignoreNoindex"), 401/403
// (no override; with "authEnv" credentials, auth.go, a failure instead) -
// and is throttled per host: one request at a time, Crawl-delay,
// Retry-After.
//
// For sources that don't fit the generic RSS/JSON model (iCal, HTML
// scraping, paginated/authenticated APIs, ...), implement Source directly
// (see example.go for a template) and append the instance below.
//
// inboxDir (<instance>/inbox/) holds hand-authored single-event files, see
// https://docs.openlitfass.org/?page=inbox; holidaysFile (<instance>/holidays.json) holds the named
// day lists their recurring events refer to. run is what the sources of
// this fetch run share: the HTTP client, the instance timezone and clock
// every source and filter works with, and the event limit per source.
func All(loaded config.Loaded, inboxDir, holidaysFile string, run Run) []Source {
	clk := run.Clock
	// A host whose source timed out is skipped for the rest of this run.
	timedOut := newHostTimeouts()

	var all, paced []Source
	for _, c := range loaded.Configs {
		if c.Disabled {
			log.Printf("source %q: disabled, skipping", c.Name)
			continue
		}

		src := newTypedSource(c, run)
		if src == nil {
			log.Printf("source %q: unknown type %q, skipping", c.Name, c.Type)
			continue
		}
		timeout := sourceTimeout(c.TimeoutSeconds)
		isPaced := false
		if usesSteps(&c) {
			src = newStepSource(c, newTypedSource, run)
			// The step source limits each request itself; the run's
			// context bounds the whole source.
			isPaced = c.RequestDelaySeconds > 0
			if isPaced {
				timeout = 0
			}
		}
		if c.Mapping != nil && c.Mapping.Price.MixesKinds() {
			log.Printf("source %q: price maps amountPath and advancePath/doorPath, using only the advance and door prices", c.Name)
		}
		if c.IgnoreRobots {
			log.Printf("source %q: ignoreRobots set, robots.txt is not checked", c.Name)
			src = withIgnoreRobots(src)
		}
		if c.IgnoreTdm {
			log.Printf("source %q: ignoreTdm set, TDM reservations are not checked", c.Name)
			src = withIgnoreTdm(src)
		}
		if c.IgnoreNoindex {
			log.Printf("source %q: ignoreNoindex set, noindex/noarchive is not checked", c.Name)
			src = withIgnoreNoindex(src)
		}
		if c.AuthEnv != "" {
			log.Printf("source %q: authEnv set, credentials from %s (or its _FILE) are sent to the host of its url", c.Name, c.AuthEnv)
			logMissingAuth(c, os.Getenv, run.InstanceDir)
			src = withAuth(src, c, run.InstanceDir)
		}
		lane := laneKey(c.URL)
		wrapped := withHostTimeouts(hardenWithin(withLimits(withCommonFilters(src, c, clk), run.MaxEvents), timeout), lane, timedOut)
		if c.Path != "" {
			wrapped = withStatusTracking(wrapped, c.Path, run.Status)
		}
		wrapped = withLane(wrapped, lane)
		if isPaced {
			paced = append(paced, wrapped)
		} else {
			all = append(all, wrapped)
		}
	}

	// Add hand-written sources here, e.g.:
	// all = append(all, harden(withCommonFilters(NewSomeICalSource(..., clk), someConfig, clk)))

	// The inbox: hand-authored single-event JSON files (see
	// https://docs.openlitfass.org/?page=inbox), the manual counterpart to the fetched
	// sources above. No withStatusTracking - it's a local directory scan,
	// not a network call, so it doesn't fail the way a remote source can;
	// per-file errors are already logged by InboxSource.Fetch itself. Still
	// gets withCommonFilters (with a bare config.SourceConfig, so no
	// daysAhead/categories restriction - only the unconditional "drop past
	// events" rule actually applies) and harden, like every other source.
	// Images: true because an inbox file is written by the instance's own
	// editors, who decide about the image themselves.
	all = append(all, harden(withCommonFilters(NewInboxSource(inboxDir, holidaysFile, clk), config.SourceConfig{Name: "inbox", Images: true}, clk)))

	return append(all, paced...)
}

// Unloaded is what All could not load. The caller counts these sources as
// failed, so their upcoming events of the previous run are carried over.
type Unloaded struct {
	// Files are the source files that are unreadable, empty or invalid.
	Files []config.SkippedFile
	// DirErr is set when the sources directory can't be listed: then
	// every source of the previous run but the inbox counts as failed.
	DirErr error
}

// newTypedSource builds the fetcher for c.Type, or returns nil for an
// unknown type.
func newTypedSource(c config.SourceConfig, run Run) Source {
	switch c.Type {
	case "rss":
		return NewRSSSource(c, run)
	case "json":
		return NewJSONSource(c, run)
	case "html":
		return NewHTMLSource(c, run)
	case "ical":
		return NewICalSource(c, run)
	case "wcs":
		return NewWCSSource(c, run)
	case "openlitfass":
		return NewInstanceSource(c, run)
	}
	return nil
}

// harden applies the two resilience wrappers every source gets, regardless
// of type - see the All() doc comment above.
func harden(src Source) Source {
	return hardenWithin(src, defaultSourceTimeout)
}

// hardenWithin is harden with a source-specific time limit; 0 leaves the
// source bounded only by the context it is fetched with.
func hardenWithin(src Source, timeout time.Duration) Source {
	if timeout <= 0 {
		return withPanicRecovery(src)
	}
	return withPanicRecovery(withTimeout(src, timeout))
}
