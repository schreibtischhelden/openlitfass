package sources

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"golang.org/x/net/html"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/htmlsel"
	"openlitfass/backend/internal/mapping"
	"openlitfass/backend/internal/model"
)

// defaultMaxRequests caps the main requests of a forEach source per run.
const defaultMaxRequests = 20

// defaultStepDays is the length of the {today}..{until} window when a
// source sets no daysAhead.
const defaultStepDays = 30

// monthsVar is the built-in variable listing the months the
// {today}..{until} window touches (YYYY-MM). With "forEach": {"var":
// "months"} each request also gets {year}, {month} and {month2} of its
// month, for exports that are paged by month.
const monthsVar = "months"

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

// baseVars are the placeholders available without any step: {today} and
// {until} (today + daysAhead, instance-local, YYYY-MM-DD) and the list
// "months" (see monthsVar).
func baseVars(daysAhead int, now time.Time) map[string][]string {
	if daysAhead <= 0 {
		daysAhead = defaultStepDays
	}
	today := now.In(model.Local)
	until := today.AddDate(0, 0, daysAhead)
	return map[string][]string{
		"today":   {today.Format("2006-01-02")},
		"until":   {until.Format("2006-01-02")},
		monthsVar: windowMonths(today, until),
	}
}

// windowMonths lists every month from from's month to until's month,
// both included, as YYYY-MM.
func windowMonths(from, until time.Time) []string {
	month := func(t time.Time) time.Time {
		y, m, _ := t.Date()
		return time.Date(y, m, 1, 0, 0, 0, 0, time.UTC)
	}
	var out []string
	for cur, last := month(from), month(until); !cur.After(last); cur = cur.AddDate(0, 1, 0) {
		out = append(out, cur.Format("2006-01"))
	}
	return out
}

// monthVars returns a copy of vars with {year}, {month} (1-12) and
// {month2} (01-12) of item, a value of monthsVar.
func monthVars(vars map[string][]string, item string) (map[string][]string, error) {
	t, err := time.Parse("2006-01", item)
	if err != nil {
		return nil, fmt.Errorf("forEach %q: %q is not a month (YYYY-MM)", monthsVar, item)
	}
	out := make(map[string][]string, len(vars)+3)
	for k, v := range vars {
		out[k] = v
	}
	out["year"] = []string{t.Format("2006")}
	out["month"] = []string{t.Format("1")}
	out["month2"] = []string{t.Format("01")}
	return out, nil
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

type compiledCollect struct {
	rule config.CollectRule
	re   *regexp.Regexp
}

func compileCollect(name string, r config.CollectRule) (compiledCollect, error) {
	c := compiledCollect{rule: r}
	if r.Regex != "" {
		re, err := regexp.Compile(r.Regex)
		if err != nil {
			return c, fmt.Errorf("collect %q: regex: %w", name, err)
		}
		c.re = re
	}
	return c, nil
}

// finish applies regex and split to raw values, trims them, drops empty
// ones and removes duplicates.
func (c compiledCollect) finish(raw []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, v := range raw {
		if c.re != nil {
			v = mapping.RegexValue(c.re, v)
		}
		parts := []string{v}
		if c.rule.Split != "" {
			parts = strings.Split(v, c.rule.Split)
		}
		for _, p := range parts {
			p = strings.TrimSpace(p)
			if p != "" && !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	return out
}

func collectHTML(body []byte, pageURL string, rules map[string]config.CollectRule) (map[string][]string, error) {
	if err := checkMarkupSize(body, maxHTMLTags); err != nil {
		return nil, err
	}
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("parse html: %w", err)
	}
	base, _ := url.Parse(pageURL)
	out := make(map[string][]string, len(rules))
	for name, r := range rules {
		if r.Selector == "" {
			return nil, fmt.Errorf("collect %q: \"selector\" is required", name)
		}
		sel, err := htmlsel.Parse(r.Selector)
		if err != nil {
			return nil, fmt.Errorf("collect %q: %w", name, err)
		}
		cc, err := compileCollect(name, r)
		if err != nil {
			return nil, err
		}
		var raw []string
		for _, n := range sel.QueryAll(doc) {
			v := htmlsel.Text(n)
			if r.Attr != "" {
				v = strings.TrimSpace(htmlsel.Attr(n, r.Attr))
				if v != "" && base != nil && (r.Attr == "href" || r.Attr == "src") {
					if abs, err := base.Parse(v); err == nil {
						v = abs.String()
					}
				}
			}
			raw = append(raw, v)
		}
		out[name] = cc.finish(raw)
	}
	return out, nil
}

func collectJSON(body []byte, rules map[string]config.CollectRule) (map[string][]string, error) {
	if err := checkJSONSize(body); err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber() // keep ids like 21063490 from turning into 2.106349e+07
	var root interface{}
	if err := dec.Decode(&root); err != nil {
		return nil, fmt.Errorf("parse json: %w", err)
	}
	out := make(map[string][]string, len(rules))
	for name, r := range rules {
		if r.Path == "" {
			return nil, fmt.Errorf("collect %q: \"path\" is required", name)
		}
		cc, err := compileCollect(name, r)
		if err != nil {
			return nil, err
		}
		var raw []string
		for _, v := range jsonValues(root, strings.Split(r.Path, ".")) {
			raw = append(raw, mapping.String(v, ""))
		}
		out[name] = cc.finish(raw)
	}
	return out, nil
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

var urlPlaceholderRe = regexp.MustCompile(`\{([A-Za-z0-9_]+)\}`)

// wholePlaceholder returns the name of the placeholder tmpl consists of
// entirely ("{item}" gives "item"), else "".
func wholePlaceholder(tmpl string) string {
	if m := urlPlaceholderRe.FindStringSubmatch(tmpl); len(m) == 2 && m[0] == tmpl {
		return m[1]
	}
	return ""
}

// checkCollectedLink returns an *OffHostError if link, a whole URL taken
// from the page at from, leaves that page's host. An empty from means the
// URL was not collected.
func checkCollectedLink(from, link string) error {
	if from == "" {
		return nil
	}
	return checkFollowUpURL("collected link", from, from, link)
}

// expandURL replaces {name} by the first value of vars[name] (or by item
// for {item}). A placeholder that is the whole URL is inserted as it is (a
// collected link); everywhere else values are query-escaped. Unknown
// placeholders are an error, so a typo doesn't turn into a request to a
// wrong URL.
func expandURL(tmpl string, vars map[string][]string, item *string) (string, error) {
	if tmpl == "" {
		return "", errors.New(`"url" is empty`)
	}
	whole := urlPlaceholderRe.FindString(tmpl) == tmpl
	var missing []string
	out := urlPlaceholderRe.ReplaceAllStringFunc(tmpl, func(m string) string {
		name := m[1 : len(m)-1]
		var v string
		switch vals, ok := vars[name]; {
		case name == "item" && item != nil:
			v = *item
		case ok && len(vals) > 0:
			v = vals[0]
		default:
			missing = append(missing, m)
			return m
		}
		if whole {
			return v
		}
		return url.QueryEscape(v)
	})
	if len(missing) > 0 {
		hint := ""
		for _, m := range missing {
			if m == "{year}" || m == "{month}" || m == "{month2}" {
				hint = ` ({year}, {month} and {month2} need "forEach": {"var": "months"})`
				break
			}
		}
		return "", fmt.Errorf("url %q: unknown placeholder %s%s", tmpl, strings.Join(missing, ", "), hint)
	}
	return out, nil
}

// mainURLs returns the URLs of the main request: one, or one per forEach
// value or batch.
func mainURLs(cfg *config.SourceConfig, vars map[string][]string) ([]string, error) {
	fe := cfg.ForEach
	if fe == nil {
		u, err := expandURL(cfg.URL, vars, nil)
		if err != nil {
			return nil, err
		}
		return []string{u}, nil
	}

	vals, ok := vars[fe.Var]
	if !ok {
		return nil, fmt.Errorf("forEach: no variable %q (collect it in a step)", fe.Var)
	}

	if fe.Param == "" {
		if fe.Var == monthsVar {
			if !strings.Contains(cfg.URL, "{item}") && !strings.Contains(cfg.URL, "{year}") {
				return nil, errors.New(`forEach "months" without "param" needs {year} or {item} in "url"`)
			}
		} else if !strings.Contains(cfg.URL, "{item}") {
			return nil, errors.New(`forEach without "param" needs {item} in "url"`)
		}
		urls := make([]string, 0, len(vals))
		for i := range vals {
			itemVars := vars
			if fe.Var == monthsVar {
				var err error
				if itemVars, err = monthVars(vars, vals[i]); err != nil {
					return nil, err
				}
			}
			u, err := expandURL(cfg.URL, itemVars, &vals[i])
			if err != nil {
				return nil, err
			}
			urls = append(urls, u)
		}
		return urls, nil
	}

	base, err := expandURL(cfg.URL, vars, nil)
	if err != nil {
		return nil, err
	}
	batch := fe.Batch
	if batch <= 0 {
		batch = 1
	}
	sep := "?"
	if strings.Contains(base, "?") {
		sep = "&"
		if strings.HasSuffix(base, "?") || strings.HasSuffix(base, "&") {
			sep = ""
		}
	}
	key := url.QueryEscape(fe.Param)
	var urls []string
	for start := 0; start < len(vals); start += batch {
		end := min(start+batch, len(vals))
		var b strings.Builder
		b.WriteString(base)
		for i, v := range vals[start:end] {
			if i == 0 {
				b.WriteString(sep)
			} else {
				b.WriteByte('&')
			}
			b.WriteString(key)
			b.WriteByte('=')
			b.WriteString(url.QueryEscape(v))
		}
		urls = append(urls, b.String())
	}
	return urls, nil
}
