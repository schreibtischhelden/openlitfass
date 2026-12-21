package sources

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/mapping"
	"openlitfass/backend/internal/model"
)

// defaultMaxRequests caps the main requests of a forEach source per run.
const defaultMaxRequests = 20

// usesSteps reports whether cfg needs stepSource: preparatory steps, a
// forEach main request or placeholders in the main URL.
func usesSteps(cfg *config.SourceConfig) bool {
	return len(cfg.Steps) > 0 || cfg.ForEach != nil || urlPlaceholderRe.MatchString(cfg.URL)
}

// stepSource runs cfg.Steps, expands the main URL (once, or once per
// forEach request) and hands each resulting URL to an ordinary source of
// cfg.Type built by build. The typed sources stay unaware of steps.
type stepSource struct {
	cfg   config.SourceConfig
	build func(config.SourceConfig) Source
	// delay and requestTimeout pace the requests (cfg.RequestDelaySeconds);
	// both zero means no pacing and no per-request limit.
	delay          time.Duration
	requestTimeout time.Duration
}

func newStepSource(cfg config.SourceConfig, build func(config.SourceConfig) Source) *stepSource {
	s := &stepSource{cfg: cfg, build: build}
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
// politeTransport doesn't eat the request's time limit: the larger of the
// two wins.
type pacer struct {
	delay     time.Duration
	timeout   time.Duration
	lastStart time.Time
	// readyAt is the host's earliest next start (politeTransport.readyAt).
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
		if err := sleepContext(ctx, wait); err != nil {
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

func (s *stepSource) Fetch(ctx context.Context) ([]model.Event, error) {
	p := &pacer{delay: s.delay, timeout: s.requestTimeout, readyAt: polite.readyAt}
	vars := baseVars(s.cfg.DaysAhead, time.Now())
	// linkFrom is, per collected variable, the URL of the step that
	// collected it: a variable used as a whole URL (a collected link) must
	// stay on that step's host (redirect.go).
	linkFrom := map[string]string{}
	for i, st := range s.cfg.Steps {
		u, _ := expandURL(st.URL, vars, nil) // only for pacing; runStep reports a bad URL
		err := checkCollectedLink(linkFrom[wholePlaceholder(st.URL)], u)
		if err == nil {
			err = p.do(ctx, u, func(ctx context.Context) error { return runStep(ctx, st, vars) })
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
		log.Printf("source %q: %d requests needed, maxRequests is %d - skipping the rest", s.cfg.Name, len(urls), maxReq)
		urls = urls[:maxReq]
	}

	mainVar := wholePlaceholder(s.cfg.URL)
	if mainVar == "item" && s.cfg.ForEach != nil {
		mainVar = s.cfg.ForEach.Var
	}

	// Month pages can repeat an event under another id, see dropSeen.
	byContent := s.cfg.ForEach != nil && s.cfg.ForEach.Var == monthsVar

	var events []model.Event
	seen := map[string]bool{}
	var firstErr error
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
				evs, err = s.build(c).Fetch(ctx)
				return err
			})
		}
		if err == nil {
			evs = dropSeen(evs, seen, byContent)
			// The requests of one run count together.
			if err := checkItemCount(len(events) + len(evs)); err != nil {
				return nil, err
			}
			events = append(events, evs...)
			continue
		}
		if BlockReason(err) != "" {
			// The publisher opted out or asked to slow down: the whole
			// source stops, so app.Fetch can report it as blocked.
			return nil, err
		}
		if ctx.Err() != nil {
			// Out of time: keep what the earlier requests returned.
			log.Printf("source %q: time limit reached after %d of %d requests", s.cfg.Name, i, len(urls))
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
		log.Printf("source %q: request failed: %s", s.cfg.Name, LogSafe(err.Error()))
	}
	if len(events) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return events, nil
}

// dropSeen removes the events whose key is already in seen and adds the
// keys of the others. Several requests of one source can return the same
// event - a series in every month page of an iCal export, an event that
// spans two months - and it should count once against the limits. The key
// is the one writer.Dedupe merges by within a source.
//
// With byContent an event is also dropped when an earlier request
// returned one with the same date, start time, title and venue under
// another id. Some month-paged exports (WordPress My Calendar) give a
// series a new UID in every month page and repeat its RRULE, so each page
// expands into the same dates again. Events of one request are never
// compared by content: two entries a publisher lists side by side stay.
func dropSeen(evs []model.Event, seen map[string]bool, byContent bool) []model.Event {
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

func runStep(ctx context.Context, st config.Step, vars map[string][]string) error {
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
	accept, fetchCtx := "text/html, */*;q=0.5", asHTMLPage(ctx)
	if st.Type == "json" {
		accept, fetchCtx = "application/json", ctx
	}
	body, err := fetchBody(fetchCtx, u, accept)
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

func fetchBody(ctx context.Context, u, accept string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Accept", accept)
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", u, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch %s: unexpected status %s", u, resp.Status)
	}
	body, err := readBody(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	return body, nil
}

// jsonValues resolves a dot-path where "*" stands for every array element;
// a path ending on an array yields its elements.
func jsonValues(node interface{}, path []string) []interface{} {
	if node == nil {
		return nil
	}
	if len(path) == 0 {
		if list, ok := node.([]interface{}); ok {
			return list
		}
		return []interface{}{node}
	}
	if path[0] == "*" {
		list, ok := node.([]interface{})
		if !ok {
			return nil
		}
		var out []interface{}
		for _, el := range list {
			out = append(out, jsonValues(el, path[1:])...)
		}
		return out
	}
	v, ok := mapping.Get(node, path[0])
	if !ok {
		return nil
	}
	return jsonValues(v, path[1:])
}
