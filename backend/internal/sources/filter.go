package sources

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"strings"
	"time"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/model"
)

// withCommonFilters wraps any Source so that, regardless of its type
// ("rss", "json", "wcs", or a hand-written one), the same three rules apply
// uniformly after Fetch: already-past events are always dropped, events
// beyond cfg.DaysAhead (if set) are dropped, and events whose Category
// isn't in cfg.Categories (if set) are dropped. This lets every source
// declare these as plain config instead of every fetcher reimplementing
// them (or forgetting to).
func withCommonFilters(inner Source, cfg config.Source, clk model.Clock, l *slog.Logger) Source {
	l = logging.OrDiscard(l)
	rules, err := compileFilterRules(cfg, l)
	return &filteringSource{inner: inner, cfg: cfg, rules: rules, err: err, clock: clk, log: l}
}

type filteringSource struct {
	inner Source
	cfg   config.Source
	// rules are the include, exclude and category rules, compiled once; err is
	// an invalid regex among them, which fails every fetch.
	rules filterRules
	err   error
	// clock decides which events are past.
	clock model.Clock
	log   *slog.Logger
}

func (f *filteringSource) Name() string { return f.inner.Name() }

func (f *filteringSource) Fetch(ctx context.Context) ([]model.Event, error) {
	if f.err != nil {
		return nil, f.err
	}
	events, err := f.inner.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	events = applyFilters(events, f.cfg, f.rules, f.clock, nil, f.log)
	readDurations(events, f.cfg.Name, f.cfg.DurationExtra, f.log)
	return events, nil
}

// Reasons filterEvents reports for a dropped event, named after the rule
// (and source config field) that dropped it.
const (
	DropPast           = "past"
	DropDaysAhead      = "daysAhead"
	DropCategoryFilter = "categoryFilter"
	DropCategories     = "categories"
	DropInclude        = "include"
	DropExclude        = "exclude"
)

// filterEvents compiles the filter rules of cfg and applies them with "today"
// taken from clk; an invalid regex is an error. dropped, if not nil, is called
// for every event a rule drops, with the event as far as it was processed and
// one of the Drop* reasons. It logs nothing.
func filterEvents(events []model.Event, cfg config.Source, clk model.Clock, dropped func(model.Event, string)) ([]model.Event, error) {
	rules, err := compileFilterRules(cfg, nil)
	if err != nil {
		return nil, err
	}
	return applyFilters(events, cfg, rules, clk, dropped, nil), nil
}

// filterRules are the compiled include, exclude and category rules of a source.
type filterRules struct {
	category         []categoryRule
	include, exclude []matchRule
}

// compileFilterRules compiles the regexes of cfg once. An invalid regex fails
// the source; rules with an unknown field or without a category are logged
// and skipped (to l, nil: not logged).
func compileFilterRules(cfg config.Source, l *slog.Logger) (filterRules, error) {
	l = logging.OrDiscard(l)
	var r filterRules
	var err error
	if r.category, err = compileCategoryRules(cfg.Name, cfg.CategoryRules, l); err != nil {
		return filterRules{}, err
	}
	if r.include, err = compileMatchRules(cfg.Name, "include", cfg.Include, l); err != nil {
		return filterRules{}, err
	}
	if r.exclude, err = compileMatchRules(cfg.Name, "exclude", cfg.Exclude, l); err != nil {
		return filterRules{}, err
	}
	return r, nil
}

//nolint:funlen,gocognit // accepted: over the size or complexity limit, split when next changed
//revive:disable-next-line:argument-limit accepted: over the argument limit, reduced when next changed
func applyFilters(events []model.Event, cfg config.Source, rules filterRules, clk model.Clock, dropped func(model.Event, string), l *slog.Logger) []model.Event {
	l = logging.OrDiscard(l)
	drop := func(e model.Event, reason string) {
		if dropped != nil {
			dropped(e, reason)
		}
	}
	today := clk.Today()

	var maxDate string
	if cfg.DaysAhead > 0 {
		if t, err := time.ParseInLocation("2006-01-02", today, clk.Loc); err == nil {
			maxDate = t.AddDate(0, 0, cfg.DaysAhead).Format("2006-01-02")
		}
	}

	cats := newSourceCategories(cfg)

	var allowedCategories map[string]bool
	if len(cfg.Categories) > 0 {
		l.Warn(`"categories" is deprecated, use "categoryFilter"`, slog.String("source", cfg.Name))
		allowedCategories = make(map[string]bool, len(cfg.Categories))
		for _, c := range cfg.Categories {
			allowedCategories[c] = true
		}
	}

	categoryRules, include, exclude := rules.category, rules.include, rules.exclude

	kept := make([]model.Event, 0, len(events))
	for _, e := range events {
		if e.Date != "" && e.Date < today {
			drop(e, DropPast) // always dropped, not configurable
			continue
		}
		if maxDate != "" && e.Date > maxDate {
			drop(e, DropDaysAhead)
			continue
		}
		markCancelledByTitle(&e)
		if e.Postponed {
			e.Cancelled = true
		}
		if cfg.Images {
			e.Image = keptImage(e.Image)
		} else {
			e.Image = ""
		}
		if e.Place == "" {
			e.Place = cfg.Place
		}
		if !cats.apply(&e) {
			drop(e, DropCategoryFilter)
			continue
		}
		for _, r := range categoryRules {
			if r.re.MatchString(fieldValue(e, r.field)) {
				e.Category = r.category
				break
			}
		}
		if allowedCategories != nil && !allowedCategories[e.Category] {
			drop(e, DropCategories)
			continue
		}
		if len(include) > 0 && !anyRuleMatches(include, e) {
			drop(e, DropInclude)
			continue
		}
		if anyRuleMatches(exclude, e) {
			drop(e, DropExclude)
			continue
		}
		kept = append(kept, e)
	}
	return kept
}

// sourceCategories is the compiled category handling of one source: split
// by categorySeparator, categoryFilter.deny/allow, categoryAttributes,
// categoryFilter.include/exclude, categoryMap. All names are compared by
// categoryKey.
type sourceCategories struct {
	separator   string
	categoryMap map[string]string
	deny, allow map[string]bool
	include     map[string]bool
	exclude     map[string]bool
	attributes  map[string]config.CategoryAttributes
}

func categoryKey(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

func categoryKeySet(names []string) map[string]bool {
	if len(names) == 0 {
		return nil
	}
	set := make(map[string]bool, len(names))
	for _, n := range names {
		set[categoryKey(n)] = true
	}
	return set
}

func newSourceCategories(cfg config.Source) sourceCategories {
	sc := sourceCategories{separator: cfg.CategorySeparator}
	if len(cfg.CategoryMap) > 0 {
		sc.categoryMap = make(map[string]string, len(cfg.CategoryMap))
		for k, v := range cfg.CategoryMap {
			sc.categoryMap[categoryKey(k)] = v
		}
	}
	if f := cfg.CategoryFilter; f != nil {
		sc.deny = categoryKeySet(f.Deny)
		sc.allow = categoryKeySet(f.Allow)
		sc.include = categoryKeySet(f.Include)
		sc.exclude = categoryKeySet(f.Exclude)
	}
	if len(cfg.CategoryAttributes) > 0 {
		sc.attributes = make(map[string]config.CategoryAttributes, len(cfg.CategoryAttributes))
		for k, v := range cfg.CategoryAttributes {
			sc.attributes[categoryKey(k)] = v
		}
	}
	return sc
}

// split returns the source's own categories of e: e.Categories if the
// source set them, else e.Category split by the separator. Trimmed, empty
// ones dropped, duplicates removed.
func (sc sourceCategories) split(e model.Event) []string {
	raw := e.Categories
	if len(raw) == 0 && e.Category != "" {
		raw = []string{e.Category}
		if sc.separator != "" {
			raw = strings.Split(e.Category, sc.separator)
		}
	}
	return uniqueCategories(raw)
}

func uniqueCategories(names []string) []string {
	seen := make(map[string]bool, len(names))
	out := make([]string, 0, len(names))
	for _, n := range names {
		n = strings.TrimSpace(n)
		if n == "" || seen[categoryKey(n)] {
			continue
		}
		seen[categoryKey(n)] = true
		out = append(out, n)
	}
	return out
}

// anyIn reports whether one of names is in set; no names counts as "".
func anyIn(set map[string]bool, names []string) bool {
	if len(names) == 0 {
		return set[""]
	}
	for _, n := range names {
		if set[categoryKey(n)] {
			return true
		}
	}
	return false
}

// apply sets e.Category, e.Categories and the category attributes of e. It
// returns false if categoryFilter.deny drops the event.
func (sc sourceCategories) apply(e *model.Event) bool {
	names := sc.split(*e)
	if anyIn(sc.deny, names) && !anyIn(sc.allow, names) {
		return false
	}
	for _, n := range names {
		if sc.attributes[categoryKey(n)].FamilyFriendly {
			e.FamilyFriendly = true
		}
	}

	kept := make([]string, 0, len(names))
	main := ""
	for _, n := range names {
		k := categoryKey(n)
		if (sc.include != nil && !sc.include[k]) || sc.exclude[k] {
			continue
		}
		if mapped, ok := sc.categoryMap[k]; ok {
			n = mapped
			if main == "" {
				main = mapped
			}
		}
		kept = append(kept, n)
	}
	kept = uniqueCategories(kept)
	if main == "" && len(kept) > 0 {
		main = kept[0]
	}
	e.Category = main
	e.Categories = nil
	if len(kept) > 0 {
		e.Categories = kept
	}
	return true
}

// Title markers for events that don't take place on this date, as
// organisers commonly write them into the title instead of a status field:
// "ABGESAGT: Lesung", "+++ Entfällt +++ Konzert", "Konzert (abgesagt)",
// "Konzert – ABGESAGT", "Neu-Zeit [VERSCHOBEN!]". A postponed event counts
// as cancelled for this slot - the new date is usually listed separately -
// and is also flagged as postponed.
// A word alone at the start is not enough ("Abgesagt – ein Theaterstück"
// could be a title), it needs a separator or brackets.
//
// The title itself is never changed: we take over what the organiser
// wrote and only derive the cancelled (and postponed) flag. Other title hints
// ("ausverkauft", "Zusatztermin", "Terminverschiebung") are deliberately
// not interpreted.
var (
	cancelWords        = `(?:abgesagt|entfällt|entfaellt|fällt aus|faellt aus|ausgefallen|verschoben|cancelled|canceled|postponed)`
	cancelPrefixRe     = regexp.MustCompile(`(?i)^\s*(?:\+{2,3}\s*` + cancelWords + `!?\s*\+{2,3}|[\[(]\s*` + cancelWords + `!?\s*[\])]|` + cancelWords + `\s*[:!])`)
	cancelSuffixRe     = regexp.MustCompile(`(?i)(?:[\[(]\s*` + cancelWords + `!?\s*[\])]|[-–—:]\s*` + cancelWords + `!?|\+{2,3}\s*` + cancelWords + `!?\s*\+{2,3})\s*$`)
	cancelUpperStartRe = regexp.MustCompile(`^\s*(?:ABGESAGT|ENTFÄLLT|FÄLLT AUS|VERSCHOBEN|CANCELLED|CANCELED|POSTPONED)\s+[-–—]?\s*\S`)
	postponeWordRe     = regexp.MustCompile(`(?i)verschoben|postponed`)
)

// markCancelledByTitle sets e.Cancelled if the title carries one of the
// markers above, and e.Postponed if that marker is "verschoben" or
// "postponed". The title stays exactly as the source wrote it.
func markCancelledByTitle(e *model.Event) {
	for _, re := range []*regexp.Regexp{cancelPrefixRe, cancelSuffixRe, cancelUpperStartRe} {
		if m := re.FindString(e.Title); m != "" {
			e.Cancelled = true
			if postponeWordRe.MatchString(m) {
				e.Postponed = true
			}
			return
		}
	}
}

// keptImage returns raw if it is an absolute https URL with a host, ""
// otherwise. Plain http would be blocked or rewritten as mixed content on
// an https site, and anything else (data:, javascript:, relative paths) has
// no business in og:image or an <img>.
func keptImage(raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return ""
	}
	return u.String()
}

type matchRule struct {
	field string
	re    *regexp.Regexp
}

// compileMatchRules compiles include/exclude rules. An invalid regex is an
// error; a rule with an unknown field is logged and skipped (an include list
// that ends up empty then keeps everything).
func compileMatchRules(source, kind string, rules []config.MatchRule, l *slog.Logger) ([]matchRule, error) {
	var out []matchRule
	for _, r := range rules {
		if r.Field == "category" {
			l.Warn(`field "category" is deprecated, use "categoryFilter"`, slog.String("source", source), slog.String("rules", kind))
		}
		m, ok, err := compileMatchRule(source, kind, r.Field, r.Regex, l)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, m)
		}
	}
	return out, nil
}

func compileMatchRule(source, kind, field, regex string, l *slog.Logger) (matchRule, bool, error) {
	switch field {
	case "title", "location", "organizer", "category", "description":
	default:
		l.Warn("rule on an unknown field skipped (title, location, organizer, category, description)", slog.String("source", source), slog.String("rules", kind), logging.Text("field", field))
		return matchRule{}, false, nil
	}
	re, err := regexp.Compile(regex)
	if err != nil {
		return matchRule{}, false, fmt.Errorf("source %q: %s on %q: invalid regex %q: %w", source, kind, field, regex, err)
	}
	return matchRule{field: field, re: re}, true, nil
}

type categoryRule struct {
	matchRule
	category string
}

// compileCategoryRules compiles categoryRules in order. An invalid regex is
// an error; a rule without a target category is logged and skipped.
func compileCategoryRules(source string, rules []config.CategoryRule, l *slog.Logger) ([]categoryRule, error) {
	var out []categoryRule
	for _, r := range rules {
		category := strings.TrimSpace(r.Category)
		if category == "" {
			l.Warn("rule without category skipped", slog.String("source", source), slog.String("rules", "categoryRules"), logging.Text("regex", r.Regex), logging.Text("field", r.Field))
			continue
		}
		m, ok, err := compileMatchRule(source, "categoryRules", r.Field, r.Regex, l)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, categoryRule{matchRule: m, category: category})
		}
	}
	return out, nil
}

func fieldValue(e model.Event, field string) string {
	switch field {
	case "title":
		return e.Title
	case "location":
		return e.Location.Name + " " + e.Location.Address
	case "organizer":
		return e.Organizer
	case "category":
		return e.Category
	case "description":
		return e.Description
	}
	return ""
}

func anyRuleMatches(rules []matchRule, e model.Event) bool {
	for _, r := range rules {
		if r.re.MatchString(fieldValue(e, r.field)) {
			return true
		}
	}
	return false
}
