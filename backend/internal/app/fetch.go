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
func openHTTPCache(inst instance.Instance, cfg settings.FetchSettings, l *slog.Logger) *httpfetch.HTTPCache {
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
//
// l receives the log of the run (nil: nothing is logged).
// wraps sources.ErrShutdown; the next run starts over.
func Fetch(ctx context.Context, client *httpfetch.Client, inst instance.Instance, cfg settings.FetchSettings, now func() time.Time, l *slog.Logger) (res FetchResult, err error) {
	l = logging.OrDiscard(l)
	ctx, stopRun := shutdownContext(ctx)
	defer stopRun()
	clk := model.Clock{Loc: inst.Location, Now: now}
	outPath := inst.EventsOutput()
	// Loaded and validated up front, before spending time fetching, so a
	// typo in the registry fails fast.
	categoryConfig, err := categories.Load(inst.CategoryRegistry())
	if err != nil {
		return res, fmt.Errorf("load category registry: %w", err)
	}

	// Everything the sources of this run share travels in run, nothing in
	// package state; only client's per-host state carries over.
	cache := openHTTPCache(inst, cfg, l)
	run := sources.Run{
		Client: client.ForRun(
			httpfetch.WithUserAgent(settings.Version, cfg.Contact),
			httpfetch.WithPrivateAddresses(cfg.AllowPrivateAddresses),
			httpfetch.WithHTTPCache(cache),
			httpfetch.WithLogger(l),
		),
		Clock:       clk,
		MaxEvents:   cfg.MaxEventsPerSource,
		Status:      &sources.StatusLog{},
		InstanceDir: inst.Dir,
		Log:         l,
	}
	loaded, unloaded := sources.Load(inst.SourcesDir(), l)
	all := sources.All(loaded, inst.InboxDir(), inst.HolidaysFile(), run)
	res.Sources = len(all)
	if len(all) == 0 {
		l.Warn("no sources configured, events file left untouched", slog.String("file", outPath))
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
	outcomes := sources.FetchAll(ctx, all)
	if sources.Interrupted(ctx) {
		return res, errInterrupted
	}

	areas := sourceAreas(loaded.Configs)
	areaPlaces := loadAreaPlaces(inst, areas, clk, l)

	var events []model.Event
	failed := map[string]bool{}
	for i, src := range all {
		o := outcomes[i]
		got, err := o.Events, o.Err
		run := SourceRun{Name: src.Name(), Events: len(got), Duration: o.Duration, Err: err, Blocked: httpfetch.BlockReason(err), CacheHits: o.CacheHits}
		res.PerSource = append(res.PerSource, run)
		if run.Blocked == httpfetch.BlockRateLimit {
			// A temporary condition, not an opt-out: like any failed source
			// it keeps its previous events.
			l.Error("source failed, rate-limited by publisher", slog.String("source", src.Name()), logging.Err(err))
			failed[src.Name()] = true
			continue
		}
		if run.Blocked != "" {
			// The publisher opted out: drop the source for this run, no
			// carry-over of its previous events.
			l.Error("source skipped, blocked by publisher", slog.String("source", src.Name()), slog.String("reason", run.Blocked), logging.Err(err))
			res.Failed = append(res.Failed, src.Name())
			continue
		}
		if err != nil {
			l.Error("source failed", slog.String("source", src.Name()), slog.Duration("duration", o.Duration), logging.Err(err))
			failed[src.Name()] = true
			continue
		}
		if area := areas[src.Name()]; area != nil {
			got = keepInArea(src.Name(), got, area, areaPlaces, l)
			res.PerSource[len(res.PerSource)-1].Events = len(got)
		}
		l.Info("source fetched", slog.String("source", src.Name()), slog.Int("events", len(got)), slog.Int("cache_hits", run.CacheHits), slog.Duration("duration", o.Duration))
		if src.Name() != "inbox" {
			categoryConfig.LimitNew(src.Name(), got, categories.MaxNewPerSource, l)
		}
		events = append(events, got...)
	}
	if cache != nil {
		pruneHTTPCache(cache, ctx.Err() == nil, l)
	}

	// The previous run keeps its ids valid (writer.Options.Previous).
	var prev []model.Event
	if len(events) > 0 {
		var err error
		if prev, err = writer.LoadPrevious(outPath); err != nil {
			l.Warn("previous events file unreadable, failed sources lose their events and earlier ids may stop working this run", slog.String("file", outPath), logging.Err(err))
		}
	}

	// A source that could not even be loaded counts as failed, so its
	// events don't vanish over a broken file or directory (logged by
	// sources.Load).
	for _, f := range unloaded.Files {
		failed[f.Name] = true
		res.PerSource = append(res.PerSource, SourceRun{Name: f.Name, Err: f.Err})
	}
	if unloaded.DirErr != nil {
		for _, name := range previousSources(prev) {
			if !failed[name] {
				failed[name] = true
				res.PerSource = append(res.PerSource, SourceRun{Name: name, Err: unloaded.DirErr})
			}
		}
	}
	for name := range failed {
		res.Failed = append(res.Failed, name)
	}
	sort.Strings(res.Failed)
	// A failed source keeps its upcoming events from the last successful
	// run instead of vanishing from the calendar, also a rate-limited one.
	// One blocked by an opt-out does not: the publisher asked not to be
	// fetched.
	if len(failed) > 0 && len(events) > 0 {
		today := clk.Today()
		for _, name := range res.Failed {
			if !failed[name] {
				continue // blocked: no carry-over
			}
			carried := writer.CarryOver(prev, map[string]bool{name: true}, today)
			for i := range res.PerSource {
				if res.PerSource[i].Name == name {
					res.PerSource[i].Carried = len(carried)
				}
			}
			if len(carried) > 0 {
				l.Info("events kept from the previous run", slog.String("source", name), slog.Int("events", len(carried)))
				events = append(events, carried...)
			}
		}
	}

	if len(events) == 0 {
		l.Error("all sources failed or returned nothing, events file left untouched", slog.Int("sources", len(all)), slog.String("file", outPath))
		return res, nil
	}

	if sources.Interrupted(ctx) {
		return res, errInterrupted
	}
	categoryConfig.ApplyAttributes(events)
	final, err := writer.WriteWith(outPath, events, writer.Options{
		BaseURL:     inst.Config.BaseURL,
		Priority:    sourcePriorities(loaded.Configs),
		FuzzyMerge:  inst.Config.FuzzyMerge,
		Previous:    prev,
		GeneratedAt: clk.Now(),
		Log:         l,
	})
	if err != nil {
		return res, fmt.Errorf("write output: %w", err)
	}
	l.Info("events written", slog.Int("events", len(final)), slog.String("file", outPath))

	// Load-bearing: the category menu and card icons depend on this file
	// being in sync with events.json.
	if err := writer.WriteCategories(inst.CategoriesOutput(), categoryConfig, final, clk.Now(), l); err != nil {
		return res, fmt.Errorf("write categories: %w", err)
	}

	// Public source list for the frontend. Takes the statuses written during
	// the run, so lastSuccess reflects this run. Best-effort.
	if err := writer.WriteSources(inst.Path("data", "sources.json"), sourceInfos(loaded.Configs, run.Status), clk.Now()); err != nil {
		l.Warn("sources.json not written", logging.Err(err))
	}

	if len(res.Failed) > 0 {
		l.Warn("sources failed this run", slog.Int("failed", len(res.Failed)), slog.Int("sources", len(all)), slog.Any("names", res.Failed))
	}
	res.Events = len(final)
	res.Written = true
	return res, nil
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
func sourcePriorities(configs []config.SourceConfig) map[string]int {
	p := make(map[string]int, len(configs))
	for _, c := range configs {
		p[c.Name] = c.Priority
	}
	return p
}

// sourceInfos lists every enabled configured source plus the inbox, in the
// public shape of data/sources.json.
func sourceInfos(configs []config.SourceConfig, statuses *sources.StatusLog) []writer.SourceInfo {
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
func fetchTimeout(s settings.FetchSettings) time.Duration {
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
