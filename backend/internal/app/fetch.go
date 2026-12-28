// Package app fetches the events of an instance (Fetch): it runs every
// source, merges the results and writes <instance>/data/, for the commands
// fetch and serve.
package app

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"openlitfass/backend/internal/categories"
	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/httpfetch"
	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/places"
	"openlitfass/backend/internal/settings"
	"openlitfass/backend/internal/sources"
	"openlitfass/backend/internal/writer"
)

// FetchResult summarises one fetch run.
type FetchResult struct {
	Sources   int           // configured sources incl. inbox
	Failed    []string      // names of sources that failed this run
	Events    int           // events written (0 if nothing was written)
	Written   bool          // data/*.json were (re)written
	Duration  time.Duration // whole run
	PerSource []SourceRun   // one entry per source in the order of sources.All, then per sources.Unloaded source
}

// SourceRun is the outcome of one source in one fetch run.
type SourceRun struct {
	Name     string
	Events   int    // events returned (0 on error)
	Carried  int    // events kept from the previous run after an error
	Blocked  string // httpfetch.BlockReason of Err, e.g. "robots"; such a source keeps no events, except after "rate-limit"
	Duration time.Duration
	Err      error
	// CacheHits counts responses the server confirmed unchanged (304),
	// served from the HTTP cache.
	CacheHits int
}

// openHTTPCache returns the instance's HTTP cache, or nil if it is switched
// off or its directory can't be created (fetching then works without it).
func openHTTPCache(inst instance.Instance, cfg settings.Fetch, l *slog.Logger) *httpfetch.HTTPCache {
	if !cfg.HTTPCache {
		l.Info("http cache off")
		return nil
	}
	cache, err := httpfetch.OpenHTTPCache(inst.HTTPCacheDir(), int64(cfg.HTTPCacheMaxMB)<<20, l)
	if err != nil {
		l.Warn("fetching without HTTP cache", logging.Err(err))
		return nil
	}
	return cache
}

// Fetch runs every source of the instance and writes
// <instance>/data/events.json, categories.json and sources.json.
//
// Side effects inside the instance directory, by design: every source file
// gets its "status" field updated, and inbox files whose date has passed are
// deleted. A source that fails keeps its upcoming events from the previous
// run (writer.CarryOver), and so does one whose source file can't be
// loaded; if the sources directory can't be listed, every source of the
// previous run but the inbox does.
//
// It returns an error only for problems that make the run pointless
// (broken category registry, write failure). "Nothing to write" is not an
// error: Written is false then, and Failed tells whether that's because
// sources failed.
//
// client holds the per-host state that outlives the run (rate limits,
// robots.txt and tdmrep.json, see httpfetch.Client.ForRun); the caller
// keeps it for as long as it fetches. now is the clock of the run
// (time.Now in production); together with inst.Location it decides
// "today" for every source, the carry-over and the generation stamps.
//
// If ctx is cancelled while the run is going (a shutdown), the run writes
// nothing - no data files, no source status - and returns an error that
// wraps sources.ErrShutdown; the next run starts over.
//
// l receives the log of the run (nil: nothing is logged).
//
//revive:disable-next-line:argument-limit accepted: over the argument limit, reduced when next changed
func Fetch(ctx context.Context, client *httpfetch.Client, inst instance.Instance, cfg settings.Fetch, now func() time.Time, l *slog.Logger) (res FetchResult, err error) {
	l = logging.OrDiscard(l)
	ctx, stopRun := shutdownContext(ctx)
	defer stopRun()
	f, err := prepareFetch(client, inst, cfg, now, l)
	if err != nil {
		return res, err
	}
	res.Sources = len(f.all)
	if len(f.all) == 0 {
		l.Warn("no sources configured, events file left untouched", slog.String("file", inst.EventsOutput()))
		return res, nil
	}

	// A backstop for the whole run (OL_FETCH_TIMEOUT, fetchTimeoutMinutes):
	// each source already has its own time limit (see sources.harden),
	// sources that pace their requests run last (see sources.All), and a
	// slow host holds up only its own sources (see sources.FetchAll), so a
	// slow source can't eat the budget of the others.
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout(cfg))
	defer cancel()

	started := time.Now()
	defer func() { res.Duration = time.Since(started) }()

	// Several hosts at a time, one source per host at a time; the
	// outcomes come back in the order of all, so what follows does not
	// depend on which source finished first.
	outcomes := sources.FetchAll(ctx, f.all)
	if sources.Interrupted(ctx) {
		return res, errInterrupted
	}
	f.collect(outcomes, &res)
	if f.cache != nil {
		pruneHTTPCache(f.cache, ctx.Err() == nil, l)
	}
	f.merge(&res)

	if len(f.events) == 0 {
		l.Error("all sources failed or returned nothing, events file left untouched", slog.Int("sources", len(f.all)), slog.String("file", inst.EventsOutput()))
		return res, nil
	}
	if sources.Interrupted(ctx) {
		return res, errInterrupted
	}
	err = f.write(&res)
	return res, err
}

// fetchRun is the state of one Fetch, passed from phase to phase: load
// (prepareFetch), run the sources (collect), merge with the previous run
// (merge) and write (write).
type fetchRun struct {
	inst           instance.Instance
	clk            model.Clock
	l              *slog.Logger
	categoryConfig categories.Config
	cache          *httpfetch.HTTPCache
	run            sources.Run
	loaded         config.Loaded
	unloaded       sources.Unloaded
	all            []sources.Source
	areas          map[string]*config.Area
	locator        *locator
	// failed are the sources that keep their previous events.
	failed map[string]bool
	events []model.Event
	// defaultDuration is that of the sources without one of their own.
	defaultDuration  int
	showEstimatedEnd bool
	durationStep     int
	// prev are the events of the previous run.
	prev []model.Event
}

// prepareFetch loads the category registry and the sources of inst.
func prepareFetch(client *httpfetch.Client, inst instance.Instance, cfg settings.Fetch, now func() time.Time, l *slog.Logger) (*fetchRun, error) {
	f := &fetchRun{inst: inst, clk: model.Clock{Loc: inst.Location, Now: now}, l: l, failed: map[string]bool{}, defaultDuration: cfg.DefaultDuration, showEstimatedEnd: cfg.ShowEstimatedEnd, durationStep: cfg.DurationStep}
	// Loaded and validated up front, before spending time fetching, so a
	// typo in the registry fails fast.
	var err error
	if f.categoryConfig, err = categories.Load(inst.CategoryRegistry()); err != nil {
		return nil, fmt.Errorf("load category registry: %w", err)
	}

	// Everything the sources of this run share travels in run, nothing in
	// package state; only client's per-host state carries over.
	f.cache = openHTTPCache(inst, cfg, l)
	f.run = sources.Run{
		Client: client.ForRun(
			httpfetch.WithUserAgent(settings.Version, cfg.Contact),
			httpfetch.WithPrivateAddresses(cfg.AllowPrivateAddresses),
			httpfetch.WithHTTPCache(f.cache),
			httpfetch.WithLogger(l),
		),
		Clock:           f.clk,
		MaxEvents:       cfg.MaxEventsPerSource,
		DaysAhead:       cfg.DaysAhead,
		DurationExtra:   cfg.DurationExtra,
		Status:          &sources.StatusLog{},
		Languages:       cfg.Languages,
		ContentLanguage: cfg.ContentLanguage,
		Translations:    &sources.TranslationLog{},
		InstanceDir:     inst.Dir,
		Log:             l,
	}
	f.run.Hours = sources.LoadHoursBook(inst.Path(places.FileName), inst.HolidaysFile(), f.clk, l)
	f.loaded, f.unloaded = sources.Load(inst.SourcesDir(), l)
	f.all = sources.All(f.loaded, inst.InboxDir(), inst.HolidaysFile(), f.run)
	return f, nil
}

// collect takes the outcomes of the sources, in the order of f.all, into
// f.events and res.
func (f *fetchRun) collect(outcomes []sources.Outcome, res *FetchResult) {
	f.areas = sourceAreas(f.loaded.Configs)
	f.locator = f.newLocator()
	for i, src := range f.all {
		f.collectSource(src.Name(), outcomes[i], res)
	}
}

// collectSource takes the outcome o of the source name.
func (f *fetchRun) collectSource(name string, o sources.Outcome, res *FetchResult) {
	l := f.l
	got, err := o.Events, o.Err
	run := SourceRun{Name: name, Events: len(got), Duration: o.Duration, Err: err, Blocked: httpfetch.BlockReason(err), CacheHits: o.CacheHits}
	res.PerSource = append(res.PerSource, run)
	if run.Blocked == httpfetch.BlockRateLimit {
		// A temporary condition, not an opt-out: like any failed source
		// it keeps its previous events.
		l.Error("source failed, rate-limited by publisher", slog.String("source", name), logging.Err(err))
		f.failed[name] = true
		return
	}
	if run.Blocked != "" {
		// The publisher opted out: drop the source for this run, no
		// carry-over of its previous events.
		l.Error("source skipped, blocked by publisher", slog.String("source", name), slog.String("reason", run.Blocked), logging.Err(err))
		res.Failed = append(res.Failed, name)
		return
	}
	if err != nil {
		l.Error("source failed", slog.String("source", name), slog.Duration("duration", o.Duration), logging.Err(err))
		f.failed[name] = true
		return
	}
	if area := f.areas[name]; area != nil {
		got = keepInArea(name, got, area, f.locator, l)
		res.PerSource[len(res.PerSource)-1].Events = len(got)
	}
	setLanguages(got, func(model.Event) string { return name }, sourceLanguages(f.loaded.Configs), f.run.ContentLanguage)
	l.Info("source fetched", slog.String("source", name), slog.Int("events", len(got)), slog.Int("cache_hits", run.CacheHits), slog.Duration("duration", o.Duration))
	if name != "inbox" {
		f.categoryConfig.LimitNew(name, got, categories.MaxNewPerSource, l)
	}
	f.events = append(f.events, got...)
}

// merge reads the previous run, counts the sources that could not be
// loaded as failed and carries the events of failed sources over.
func (f *fetchRun) merge(res *FetchResult) {
	// The previous run keeps its ids valid (writer.Options.Previous).
	if len(f.events) > 0 {
		var err error
		if f.prev, err = writer.LoadPrevious(f.inst.EventsOutput()); err != nil {
			f.l.Warn("previous events file unreadable, failed sources lose their events and earlier ids may stop working this run", slog.String("file", f.inst.EventsOutput()), logging.Err(err))
		}
		setLanguages(f.prev, func(e model.Event) string { return e.SourceName }, sourceLanguages(f.loaded.Configs), f.run.ContentLanguage)
		if err := writer.LoadTranslations(f.inst.DataDir(), f.prev, f.run.Languages); err != nil {
			f.l.Warn("previous translations unreadable, a failed source or language loses them this run", logging.Err(err))
		}
	}
	f.markUnloaded(res)
	for name := range f.failed {
		res.Failed = append(res.Failed, name)
	}
	sort.Strings(res.Failed)
	f.carryOver(res)
}

// markUnloaded counts a source that could not even be loaded as failed, so
// its events don't vanish over a broken file or directory (logged by
// sources.Load).
func (f *fetchRun) markUnloaded(res *FetchResult) {
	for _, file := range f.unloaded.Files {
		f.failed[file.Name] = true
		res.PerSource = append(res.PerSource, SourceRun{Name: file.Name, Err: file.Err})
	}
	if f.unloaded.DirErr == nil {
		return
	}
	for _, name := range previousSources(f.prev) {
		if !f.failed[name] {
			f.failed[name] = true
			res.PerSource = append(res.PerSource, SourceRun{Name: name, Err: f.unloaded.DirErr})
		}
	}
}

// carryOver keeps the upcoming events of a failed source from the last
// successful run instead of letting them vanish from the calendar, also
// of a rate-limited one. One blocked by an opt-out does not: the publisher
// asked not to be fetched.
func (f *fetchRun) carryOver(res *FetchResult) {
	if len(f.failed) == 0 || len(f.events) == 0 {
		return
	}
	today := f.clk.Today()
	for _, name := range res.Failed {
		if !f.failed[name] {
			continue // blocked: no carry-over
		}
		carried := writer.CarryOver(f.prev, map[string]bool{name: true}, today)
		f.categoryConfig.ClearFallback(carried)
		for i := range res.PerSource {
			if res.PerSource[i].Name == name {
				res.PerSource[i].Carried = len(carried)
			}
		}
		if len(carried) > 0 {
			f.l.Info("events kept from the previous run", slog.String("source", name), slog.Int("events", len(carried)))
			f.events = append(f.events, carried...)
		}
	}
}

// write writes events.json, categories.json and sources.json.
func (f *fetchRun) write(res *FetchResult) error {
	l, inst, outPath := f.l, f.inst, f.inst.EventsOutput()
	f.categoryConfig.ApplyAttributes(f.events)
	final, err := writer.WriteWith(outPath, f.events, writer.Options{
		BaseURL:            inst.Config.BaseURL,
		Priority:           sourcePriorities(f.loaded.Configs),
		DefaultDuration:    defaultDurations(f.loaded.Configs, f.defaultDuration),
		DurationStep:       durationSteps(f.loaded.Configs, f.durationStep),
		ShowEstimatedEnd:   showEstimatedEnds(f.loaded.Configs, f.showEstimatedEnd),
		FuzzyMerge:         inst.Config.FuzzyMerge,
		Categories:         f.categoryConfig,
		Previous:           f.prev,
		Locate:             func(events []model.Event) { f.locator.locateEvents(events, l) },
		FailedTranslations: f.run.Translations.Failed(),
		ContentLanguage:    f.run.ContentLanguage,
		GeneratedAt:        f.clk.Now(),
		Log:                l,
	})
	if err != nil {
		return fmt.Errorf("write output: %w", err)
	}
	l.Info("events written", slog.Int("events", len(final)), slog.String("file", outPath))

	f.locator.writePlaces(inst.Path("data", places.CoordinatesFile), l)
	if err := writer.WriteTranslations(inst.DataDir(), final, f.run.Languages); err != nil {
		return fmt.Errorf("write translations: %w", err)
	}

	// Load-bearing: the category menu and card icons depend on this file
	// being in sync with events.json.
	if err := writer.WriteCategories(inst.CategoriesOutput(), f.categoryConfig, final, f.clk.Now(), l); err != nil {
		return fmt.Errorf("write categories: %w", err)
	}

	// Public source list for the frontend. Takes the statuses written during
	// the run, so lastSuccess reflects this run. Best-effort.
	if err := writer.WriteSources(inst.Path("data", "sources.json"), sourceInfos(f.loaded.Configs, f.run.Status), f.clk.Now()); err != nil {
		l.Warn("sources.json not written", logging.Err(err))
	}

	if len(res.Failed) > 0 {
		l.Warn("sources failed this run", slog.Int("failed", len(res.Failed)), slog.Int("sources", len(f.all)), slog.Any("names", res.Failed))
	}
	res.Events = len(final)
	res.Written = true
	return nil
}

// previousSources lists the sources of the events of the previous run,
// without the inbox, sorted.
func previousSources(prev []model.Event) []string {
	seen := map[string]bool{}
	var names []string
	for _, e := range prev {
		if e.SourceName == "" || e.SourceName == "inbox" || seen[e.SourceName] {
			continue
		}
		seen[e.SourceName] = true
		names = append(names, e.SourceName)
	}
	sort.Strings(names)
	return names
}

// sourcePriorities maps source name -> "priority" from its source file.
func sourcePriorities(configs []config.Source) map[string]int {
	p := make(map[string]int, len(configs))
	for _, c := range configs {
		p[c.Name] = c.Priority
	}
	return p
}

// defaultDurations gives the "defaultDuration" of a source: that of its file
// or preset, else instance (also for the inbox).
func defaultDurations(configs []config.Source, instance int) func(string) int {
	own := make(map[string]int, len(configs))
	for _, c := range configs {
		own[c.Name] = c.DefaultDuration
	}
	return func(source string) int {
		if minutes := own[source]; minutes > 0 {
			return minutes
		}
		return instance
	}
}

// durationSteps gives the "durationStep" of a source: that of its file or
// preset, else instance (also for the inbox). A negative one counts as none.
func durationSteps(configs []config.Source, instance int) func(string) int {
	own := make(map[string]*int, len(configs))
	for _, c := range configs {
		own[c.Name] = c.DurationStep
	}
	return func(source string) int {
		if step := own[source]; step != nil && *step >= 0 {
			return *step
		}
		return instance
	}
}

// showEstimatedEnds gives the "showEstimatedEnd" of a source: that of its file
// or preset, else instance (also for the inbox).
func showEstimatedEnds(configs []config.Source, instance bool) func(string) bool {
	own := make(map[string]*bool, len(configs))
	for _, c := range configs {
		own[c.Name] = c.ShowEstimatedEnd
	}
	return func(source string) bool {
		if show := own[source]; show != nil {
			return *show
		}
		return instance
	}
}

// sourceInfos lists every enabled configured source plus the inbox, in the
// public shape of data/sources.json.
func sourceInfos(configs []config.Source, statuses *sources.StatusLog) []writer.SourceInfo {
	infos := make([]writer.SourceInfo, 0, len(configs))
	for _, c := range configs {
		if c.Disabled {
			continue
		}
		info := writer.SourceInfo{Name: c.Name, Label: c.Label, Homepage: c.Homepage}
		if info.Label == "" {
			info.Label = c.Name
		}
		if info.Homepage == "" && c.Type == "openlitfass" {
			info.Homepage = c.URL
		}
		status := c.Status
		if st, ok := statuses.Status(c.Path); ok {
			status = &st
		}
		if status != nil {
			info.LastSuccess = status.LastSuccess
		}
		infos = append(infos, info)
	}
	infos = append(infos, writer.SourceInfo{Name: "inbox", Label: "Von Hand eingetragen"})
	return infos
}

// fetchTimeout is the Timeout of s, else instance.DefaultFetchTimeout.
func fetchTimeout(s settings.Fetch) time.Duration {
	if s.Timeout <= 0 {
		return instance.DefaultFetchTimeout
	}
	return s.Timeout
}

// pruneHTTPCache tidies the cache after a run; complete says every source
// got its turn, so the entries the run did not use are no longer needed.
func pruneHTTPCache(cache *httpfetch.HTTPCache, complete bool, l *slog.Logger) {
	res, err := cache.Prune(complete)
	if err != nil {
		l.Warn("http cache not tidied", logging.Err(err))
	}
	if res.Removed > 0 {
		l.Info("http cache tidied", slog.Int("removed", res.Removed), slog.Int("entries", res.Entries), slog.Int64("bytes", res.Bytes))
	}
	if res.UsedOverSize > 0 {
		l.Warn("http cache: the responses of this run alone exceed the size limit, raise the limit", slog.Int("removed", res.UsedOverSize), slog.String("env", settings.EnvHTTPCacheMaxMB), slog.String("key", "httpCacheMaxMB"))
	}
}

// errInterrupted is what Fetch returns when its context was cancelled.
var errInterrupted = fmt.Errorf("fetch interrupted: %w", sources.ErrShutdown)

// shutdownContext returns a context that carries the values of parent and
// is cancelled with the cause sources.ErrShutdown when parent is done, so
// the sources can tell a shutdown from a time limit. The run's own time
// limit is derived from it later and keeps its own cause.
func shutdownContext(parent context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancelCause(context.WithoutCancel(parent))
	if parent.Err() != nil {
		cancel(sources.ErrShutdown) // not left to the goroutine of AfterFunc
	}
	stop := context.AfterFunc(parent, func() { cancel(sources.ErrShutdown) })
	return ctx, func() {
		stop()
		cancel(nil)
	}
}
