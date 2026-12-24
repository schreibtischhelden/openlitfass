package sources

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/httpfetch"
	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/mapping"
	"openlitfass/backend/internal/model"
)

// defaultMaxPages caps JSON pagination when a source sets nextPath but no
// maxPages.
const defaultMaxPages = 10

type jsonSource struct {
	cfg config.Source
	run Run
}

func newJSONSource(cfg config.Source, run Run) *jsonSource {
	return &jsonSource{cfg: cfg, run: run}
}

func (s *jsonSource) Name() string { return s.cfg.Name }

// Fetch reads cfg.URL and, if cfg.NextPath is set, follows the next-page
// URLs (see config.Source.NextPath for when it stops).
func (s *jsonSource) Fetch(ctx context.Context) ([]model.Event, error) {
	return s.fetch(ctx, s.run.Client.HTTPClient(), s.run.Clock.Frozen())
}

// fetch is Fetch with the client that makes the requests and the clock the
// mapping takes as now (RunSample serves a sample through client).
//
//nolint:gocognit // accepted: over the size or complexity limit, split when next changed
func (s *jsonSource) fetch(ctx context.Context, client *http.Client, clk model.Clock) ([]model.Event, error) {
	// Mapping is a pointer (see config.Source doc comment) so "wcs"
	// sources don't carry an empty mapping block; "rss"/"json" sources
	// always set it, but fall back to the zero value defensively rather
	// than panicking on a config mistake.
	m, err := compiledMapping(s.cfg)
	if err != nil {
		return nil, err
	}
	exp, err := newExpander(s.cfg, s.run.Hours, s.run.logger())
	if err != nil {
		return nil, err
	}

	maxPages := 1
	if s.cfg.NextPath != "" {
		maxPages = s.cfg.MaxPages
		if maxPages <= 0 {
			maxPages = defaultMaxPages
		}
	}
	maxDate := windowEnd(s.cfg.DaysAhead, clk)

	var events []model.Event
	url := s.cfg.URL
	seen := map[string]bool{}
	for page := 1; page <= maxPages && url != "" && !seen[url]; page++ {
		seen[url] = true
		root, list, err := s.fetchPage(ctx, client, url)
		if err != nil {
			if page == 1 {
				return nil, err
			}
			// A later page failing shouldn't throw away what we have
			// (returning an error would - see withCommonFilters/harden).
			s.run.logger().Warn("page failed, keeping the events of earlier pages", slog.String("source", s.cfg.Name), slog.Int("page", page), slog.Int("events", len(events)), logging.Err(err))
			break
		}

		if err := checkItemCount(len(events)+len(list), s.run.MaxEvents); err != nil {
			return nil, err
		}
		var beyond bool
		events, beyond, err = s.addPage(events, list, &m, exp, maxDate, clk)
		if err != nil {
			return nil, err
		}
		if beyond {
			break // whole page outside the daysAhead window: stop paginating
		}

		pageURL := url
		url = ""
		if s.cfg.NextPath != "" {
			url = mapping.String(root, s.cfg.NextPath)
		}
		// The response names the next page; it stays on the source's host.
		if err := httpfetch.CheckFollowUpURL("next page", s.cfg.URL, pageURL, url); err != nil {
			s.run.logger().Warn("next page not followed, keeping the events so far", slog.String("source", s.cfg.Name), slog.Int("pages", page), slog.Int("events", len(events)), logging.Err(err))
			break
		}
	}
	return events, nil
}

// addPage appends the events of the items of one page. beyond reports that
// the page is not empty and every item of it is after maxDate.
//
//revive:disable-next-line:argument-limit accepted: the parts of one page
func (s *jsonSource) addPage(events []model.Event, list []interface{}, m *mapping.Rules, exp *expander, maxDate string, clk model.Clock) (all []model.Event, beyond bool, err error) {
	beyond = len(list) > 0
	for _, item := range list {
		ev := mapping.BuildEvent(item, m, s.cfg.Name, clk)
		events = append(events, exp.expand(ev, m.LastDay(item, ev, clk), m.EventHours(item), clk)...)
		if err := checkItemCount(len(events), s.run.MaxEvents); err != nil {
			return nil, false, err
		}
		if maxDate == "" || ev.Date == "" || ev.Date <= maxDate {
			beyond = false
		}
	}
	return events, beyond, nil
}

func (s *jsonSource) fetchPage(ctx context.Context, client *http.Client, url string) (interface{}, []interface{}, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("fetch %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("fetch %s: unexpected status %s", url, resp.Status)
	}

	body, err := httpfetch.ReadBody(resp.Body)
	if err != nil {
		return nil, nil, fmt.Errorf("read response: %w", err)
	}

	if err := checkJSONSize(body); err != nil {
		return nil, nil, err
	}
	root, err := mapping.DecodeJSON(body)
	if err != nil {
		return nil, nil, fmt.Errorf("parse json: %w", err)
	}

	items := root
	if s.cfg.ItemsPath != "" {
		v, ok := mapping.Get(root, s.cfg.ItemsPath)
		if !ok {
			return nil, nil, fmt.Errorf("itemsPath %q not found in response", s.cfg.ItemsPath)
		}
		items = v
	}

	list, ok := items.([]interface{})
	if !ok {
		return nil, nil, fmt.Errorf("itemsPath %q does not point to an array", s.cfg.ItemsPath)
	}
	return root, list, nil
}

// windowEnd returns the last date (YYYY-MM-DD, instance-local) inside a
// daysAhead window starting today of clk, or "" for no window.
func windowEnd(daysAhead int, clk model.Clock) string {
	if daysAhead <= 0 {
		return ""
	}
	return clk.LocalNow().AddDate(0, 0, daysAhead).Format("2006-01-02")
}

// compiledMapping returns a copy of cfg's mapping with its regexes compiled
// once for the whole fetch. An invalid regex fails the source.
func compiledMapping(cfg config.Source) (mapping.Rules, error) {
	m := mapping.Rules{}
	if cfg.Mapping != nil {
		m = *cfg.Mapping
	}
	if err := m.Compile(); err != nil {
		return m, fmt.Errorf("source %q: %w", cfg.Name, err)
	}
	return m, nil
}
