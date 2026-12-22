package sources

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/httpfetch"
	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/model"
)

// defaultMaxRequests caps the main requests of a forEach source per run.
const defaultMaxRequests = 20

// usesSteps reports whether cfg needs stepSource: preparatory steps, a
// forEach main request or placeholders in the main URL.
func usesSteps(cfg *config.Source) bool {
	return len(cfg.Steps) > 0 || cfg.ForEach != nil || urlPlaceholderRe.MatchString(cfg.URL)
}

// stepSource runs cfg.Steps, expands the main URL (once, or once per
// forEach request) and hands each resulting URL to an ordinary source of
// cfg.Type built by build. The typed sources stay unaware of steps.
type stepSource struct {
	cfg   config.Source
	build func(config.Source, Run) Source
	run   Run
	// delay and requestTimeout pace the requests (cfg.RequestDelaySeconds);
	// both zero means no pacing and no per-request limit.
	delay          time.Duration
	requestTimeout time.Duration
}

func newStepSource(cfg config.Source, build func(config.Source, Run) Source, run Run) *stepSource {
	s := &stepSource{cfg: cfg, build: build, run: run}
	if cfg.RequestDelaySeconds > 0 {
		s.delay = time.Duration(cfg.RequestDelaySeconds) * time.Second
		s.requestTimeout = sourceTimeout(cfg.TimeoutSeconds)
	}
	return s
}

func (s *stepSource) Name() string { return s.cfg.Name }

// pacer spaces the requests of one Fetch at least delay apart (start to
// start) and gives each its own time limit. If the host's robots.txt
// Crawl-delay is longer, the pacer waits for that instead, so the wait in
// the transport (httpfetch) doesn't eat the request's time limit: the larger of the
// two wins.
type pacer struct {
	delay     time.Duration
	timeout   time.Duration
	lastStart time.Time
	// readyAt is the host's earliest next start (httpfetch.Client.ReadyAt).
	readyAt func(ctx context.Context, rawURL string) time.Time
}

// do runs request, which fetches rawURL (placeholders filled in).
func (p *pacer) do(ctx context.Context, rawURL string, request func(context.Context) error) error {
	var next time.Time
	if p.delay > 0 && !p.lastStart.IsZero() {
		next = p.lastStart.Add(p.delay)
	}
	if p.readyAt != nil {
		if host := p.readyAt(ctx, rawURL); host.After(next) {
			next = host
		}
	}
	if wait := time.Until(next); wait > 0 {
		if err := httpfetch.Sleep(ctx, wait); err != nil {
			return err
		}
	}
	p.lastStart = time.Now()
	if p.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, p.timeout)
		defer cancel()
	}
	return request(ctx)
}

//nolint:funlen,gocognit // existing code over the size and complexity limits, reduced on its next change (#238)
func (s *stepSource) Fetch(ctx context.Context) ([]model.Event, error) {
	p := &pacer{delay: s.delay, timeout: s.requestTimeout, readyAt: s.run.Client.ReadyAt}
	clk := s.run.Clock.Frozen()
	run := s.run
	run.Clock = clk
	vars := baseVars(s.cfg.DaysAhead, clk.LocalNow())
	// linkFrom is, per collected variable, the URL of the step that
	// collected it: a variable used as a whole URL (a collected link) must
	// stay on that step's host (httpfetch.CheckFollowUpURL).
	linkFrom := map[string]string{}
	for i, st := range s.cfg.Steps {
		u, _ := expandURL(st.URL, vars, nil) // only for pacing; runStep reports a bad URL
		err := checkCollectedLink(linkFrom[wholePlaceholder(st.URL)], u)
		if err == nil {
			err = p.do(ctx, u, func(ctx context.Context) error { return runStep(ctx, s.run.Client, st, vars) })
		}
		if err != nil {
			return nil, fmt.Errorf("step %d: %w", i+1, err)
		}
		for name := range st.Collect {
			linkFrom[name] = u
		}
	}

	urls, err := mainURLs(&s.cfg, vars)
	if err != nil {
		return nil, err
	}
	maxReq := s.cfg.MaxRequests
	if maxReq <= 0 {
		maxReq = defaultMaxRequests
	}
	if len(urls) > maxReq {
		s.run.logger().Warn("more requests needed than maxRequests, skipping the rest", slog.String("source", s.cfg.Name), slog.Int("requests", len(urls)), slog.Int("max_requests", maxReq))
		urls = urls[:maxReq]
	}

	mainVar := wholePlaceholder(s.cfg.URL)
	if mainVar == "item" && s.cfg.ForEach != nil {
		mainVar = s.cfg.ForEach.Var
	}

	// Month pages can repeat an event under another id, see dropSeen.
	match := sameKey
	if s.cfg.ForEach != nil && s.cfg.ForEach.Var == monthsVar {
		match = sameKeyOrContent
	}

	var events []model.Event
	seen := map[string]bool{}
	var firstErr error
	var failed []error
	for i, u := range urls {
		c := s.cfg
		c.URL = u
		c.Steps, c.ForEach = nil, nil
		var evs []model.Event
		err := ctx.Err()
		if err == nil {
			err = checkCollectedLink(linkFrom[mainVar], u)
		}
		if err == nil {
			err = p.do(ctx, u, func(ctx context.Context) error {
				var err error
				evs, err = s.build(c, run).Fetch(ctx)
				return err
			})
		}
		if err == nil {
			evs = dropSeen(evs, seen, match)
			// The requests of one run count together.
			if err := checkItemCount(len(events)+len(evs), s.run.MaxEvents); err != nil {
				return nil, err
			}
			events = append(events, evs...)
			continue
		}
		if httpfetch.BlockReason(err) != "" {
			// The publisher opted out or asked to slow down: the whole
			// source stops, so app.Fetch can report it as blocked.
			return nil, err
		}
		if ctx.Err() != nil {
			// Out of time: keep what the earlier requests returned.
			s.run.logger().Warn("time limit reached, keeping the events so far", slog.String("source", s.cfg.Name), slog.Int("done", i), slog.Int("requests", len(urls)))
			if firstErr == nil {
				firstErr = ctx.Err()
			}
			break
		}
		// One failing batch shouldn't throw away the others (same rule as
		// later pages of a json source), also when it ran into its own
		// per-request time limit.
		if firstErr == nil {
			firstErr = err
		}
		failed = append(failed, err)
	}
	if len(events) == 0 && firstErr != nil {
		// app.Fetch logs the error returned here; logging it too would
		// report it twice.
		return nil, firstErr
	}
	// Only the failures of a run that keeps partial results are logged
	// here; nobody else sees them.
	for _, err := range failed {
		s.run.logger().Warn("request failed, keeping the events of the others", slog.String("source", s.cfg.Name), logging.Err(err))
	}
	return events, nil
}

// seenMatch says which earlier events make dropSeen drop an event.
type seenMatch int

const (
	// sameKey drops an event whose key an earlier one had.
	sameKey seenMatch = iota
	// sameKeyOrContent also drops an event whose content an event of an
	// earlier request had.
	sameKeyOrContent
)

// dropSeen removes the events whose key is already in seen and adds the
// keys of the others. Several requests of one source can return the same
// event - a series in every month page of an iCal export, an event that
// spans two months - and it should count once against the limits. The key
// is the one merge.Dedupe merges by within a source.
//
// With sameKeyOrContent an event is also dropped when an earlier request
// returned one with the same date, start time, title and venue under
// another id. Some month-paged exports (WordPress My Calendar) give a
// series a new UID in every month page and repeat its RRULE, so each page
// expands into the same dates again. Events of one request are never
// compared by content: two entries a publisher lists side by side stay.
func dropSeen(evs []model.Event, seen map[string]bool, match seenMatch) []model.Event {
	byContent := match == sameKeyOrContent
	out := evs[:0]
	var contents []string
	for i := range evs {
		e := &evs[i]
		content := "\x00" + strings.Join([]string{e.Date, e.StartTime, e.Title, e.Location.Name}, "|")
		key := e.Source.SourceID
		if key == "" {
			key = content
		}
		if seen[key] || (byContent && seen[content]) {
			continue
		}
		seen[key] = true
		if byContent && key != content {
			contents = append(contents, content)
		}
		out = append(out, *e)
	}
	for _, c := range contents {
		seen[c] = true
	}
	return out
}

func runStep(ctx context.Context, client *httpfetch.Client, st config.Step, vars map[string][]string) error {
	if len(st.Collect) == 0 {
		return errors.New(`"collect" is empty`)
	}
	if _, ok := st.Collect[monthsVar]; ok {
		return fmt.Errorf("collect %q: the name is built in, choose another", monthsVar)
	}
	u, err := expandURL(st.URL, vars, nil)
	if err != nil {
		return err
	}
	accept, fetchCtx := "text/html, */*;q=0.5", httpfetch.AsHTMLPage(ctx)
	if st.Type == "json" {
		accept, fetchCtx = "application/json", ctx
	}
	body, err := fetchBody(fetchCtx, client, u, accept)
	if err != nil {
		return err
	}

	var collected map[string][]string
	switch st.Type {
	case "", "html":
		collected, err = collectHTML(body, u, st.Collect)
	case "json":
		collected, err = collectJSON(body, st.Collect)
	default:
		return fmt.Errorf("unknown step type %q", st.Type)
	}
	if err != nil {
		return err
	}
	for name, vals := range collected {
		if len(vals) == 0 {
			return fmt.Errorf("collect %q found nothing on %s", name, u)
		}
		vars[name] = vals
	}
	return nil
}

func fetchBody(ctx context.Context, client *httpfetch.Client, u, accept string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Accept", accept)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", u, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch %s: unexpected status %s", u, resp.Status)
	}
	body, err := httpfetch.ReadBody(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	return body, nil
}
