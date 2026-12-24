package categories

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"sort"
	"strings"

	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/strictjson"
)

// Entry is one row of data/categories.json, and - same shape, reused
// rather than duplicated - also one row of the "categories" array in
// <instance>/categories.json (see rawFile).
type Entry struct {
	Name string   `json:"name"`
	Icon []string `json:"icon"`
	// Group, if set, names another category this one belongs to, e.g. Kino
	// and Theater in group Kultur: the frontend lists them under it, and
	// choosing the group filters for all of its members.
	Group string `json:"group,omitempty"`
	// FamilyFriendly marks every event that has this category (as main
	// category or in its list) as family-friendly; see ApplyAttributes.
	FamilyFriendly bool `json:"familyFriendly,omitempty"`
}

// Config is the loaded, ready-to-use form of <instance>/categories.json:
// Registry for O(1) name->icon lookups, Order for the fixed display
// sequence (the order the JSON file lists the categories in, and so the
// order of the menu in the front end), and
// Fallback for the name whose icon stands in for any Category value
// Registry doesn't recognize (see Build).
type Config struct {
	Registry map[string][]string
	Groups   map[string]string // member -> group
	Order    []string
	Fallback string
	// FamilyFriendly holds the categories whose events are family-friendly.
	FamilyFriendly map[string]bool
}

// ApplyAttributes switches on the attributes of the categories each event
// has (Category and Categories). It never switches one off.
func (c Config) ApplyAttributes(events []model.Event) {
	if len(c.FamilyFriendly) == 0 {
		return
	}
	for i := range events {
		e := &events[i]
		if c.FamilyFriendly[e.Category] {
			e.FamilyFriendly = true
			continue
		}
		for _, name := range e.Categories {
			if c.FamilyFriendly[name] {
				e.FamilyFriendly = true
				break
			}
		}
	}
}

// rawFile is the on-disk shape of <instance>/categories.json - kept
// separate from Config so Load can fully validate the file (duplicate
// names, missing icons, an unresolvable fallback, ...) before handing
// callers something that's actually convenient to use, instead of
// re-deriving a map from a slice on every Build call.
type rawFile struct {
	Fallback   string  `json:"fallback"`
	Categories []Entry `json:"categories"`
}

// Load reads and validates path (see <instance>/categories.json),
// building the Registry/Order/Fallback trio Build needs.
//
// This is load-bearing, not best-effort, deliberately: a missing or broken
// category registry would mean every event silently loses its icon in the
// frontend, which is a much worse failure mode than cmd/fetch refusing to
// run until the file is fixed - the same reasoning writer.WriteCategories
// already applies to data/categories.json itself (see cmd/fetch/main.go).
//
//nolint:gocognit // existing code over the size and complexity limits, reduced on its next change (#238)
func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read %s: %w", path, err)
	}

	var raw rawFile
	if err := json.Unmarshal(data, &raw); err != nil {
		return Config{}, fmt.Errorf("parse %s: %w", path, err)
	}
	if err := strictjson.Check(data, &raw); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}

	if raw.Fallback == "" {
		return Config{}, fmt.Errorf(`%s: "fallback" is required`, path)
	}
	if len(raw.Categories) == 0 {
		return Config{}, fmt.Errorf(`%s: "categories" is empty`, path)
	}

	registry := make(map[string][]string, len(raw.Categories))
	groups := map[string]string{}
	familyFriendly := map[string]bool{}
	order := make([]string, 0, len(raw.Categories))
	for _, c := range raw.Categories {
		if c.Name == "" {
			return Config{}, fmt.Errorf(`%s: a category entry is missing "name"`, path)
		}
		if len(c.Icon) == 0 {
			return Config{}, fmt.Errorf(`%s: category %q has no "icon" path data`, path, c.Name)
		}
		if _, dup := registry[c.Name]; dup {
			return Config{}, fmt.Errorf("%s: category %q is listed twice", path, c.Name)
		}
		registry[c.Name] = c.Icon
		if c.Group != "" {
			groups[c.Name] = c.Group
		}
		if c.FamilyFriendly {
			familyFriendly[c.Name] = true
		}
		order = append(order, c.Name)
	}

	if _, ok := registry[raw.Fallback]; !ok {
		return Config{}, fmt.Errorf("%s: fallback %q is not one of the listed categories", path, raw.Fallback)
	}
	for member, group := range groups {
		if _, ok := registry[group]; !ok || group == member {
			return Config{}, fmt.Errorf("%s: category %q: group %q is not another listed category", path, member, group)
		}
		if _, nested := groups[group]; nested {
			return Config{}, fmt.Errorf("%s: category %q: group %q is itself in a group (only one level)", path, member, group)
		}
	}

	return Config{Registry: registry, Groups: groups, Order: order, Fallback: raw.Fallback, FamilyFriendly: familyFriendly}, nil
}

// Build returns the full category menu for a set of events: every category
// in c.Order, always, in that order - deliberately independent of which
// categories currently have events, so the menu bar stays visually stable
// run to run - plus any Category value actually present in events that
// c.Registry doesn't know about yet, appended alphabetically with
// c.Fallback's icon.
//
// That second part is what makes the interface handle categories "growing
// dynamically": a new source (or a wcs categoryMap gap) can introduce a
// category nobody has taught the registry about, and instead of the run
// failing or the value silently vanishing, it still shows up - with a
// generic icon and a loud log line pointing at exactly where to add a
// dedicated one.
func (c Config) Build(events []model.Event, l *slog.Logger) []Entry {
	known := make(map[string]bool, len(c.Order))
	entries := make([]Entry, 0, len(c.Order))
	for _, name := range c.Order {
		entries = append(entries, Entry{Name: name, Icon: c.Registry[name], Group: c.Groups[name]})
		known[name] = true
	}

	seen := make(map[string]bool)
	var newOnes []string
	for _, e := range events {
		if e.Category == "" || known[e.Category] || seen[e.Category] {
			continue
		}
		seen[e.Category] = true
		newOnes = append(newOnes, e.Category)
	}
	sort.Strings(newOnes)

	for _, name := range newOnes {
		entries = append(entries, Entry{Name: name, Icon: c.Registry[c.Fallback]})
	}
	if len(newOnes) > 0 {
		logging.OrDiscard(l).Warn("categories without a dedicated icon, add them to <instance>/categories.json",
			slog.Int("count", len(newOnes)), slog.String("fallback", c.Fallback), logging.Text("categories", nameList(newOnes)))
	}

	return entries
}

// MaxNewPerSource is the number of categories outside the registry that one
// source may introduce in a run. A source without categoryMap brings the
// publisher's own names, which is a few dozen at most; without a limit a
// feed could fill the filter menu and data/categories.json with thousands.
const MaxNewPerSource = 50

// LimitNew bounds the categories outside the registry that events (the
// events of one source) introduce: the first limit names stay, an event
// whose main category is a further one moves to the fallback category, and
// further names are removed from Event.Categories.
//
//nolint:gocognit // existing code over the size and complexity limits, reduced on its next change (#238)
func (c Config) LimitNew(source string, events []model.Event, limit int, l *slog.Logger) {
	admitted := map[string]bool{}
	refused := map[string]bool{}
	admit := func(name string) bool {
		if _, known := c.Registry[name]; known || name == "" || admitted[name] {
			return true
		}
		if len(admitted) < limit {
			admitted[name] = true
			return true
		}
		refused[name] = true
		return false
	}

	moved := 0
	for i := range events {
		e := &events[i]
		if !admit(e.Category) {
			e.Category = c.Fallback
			moved++
		}
		for j, name := range e.Categories {
			if admit(name) {
				continue
			}
			kept := append([]string(nil), e.Categories[:j]...)
			for _, rest := range e.Categories[j+1:] {
				if admit(rest) {
					kept = append(kept, rest)
				}
			}
			e.Categories = kept
			if len(kept) == 0 {
				e.Categories = nil
			}
			break
		}
	}
	if len(refused) > 0 {
		logging.OrDiscard(l).Warn("too many categories outside <instance>/categories.json, map them with categoryMap",
			slog.String("source", source), slog.Int("limit", limit), slog.Int("dropped", len(refused)),
			slog.Int("moved", moved), slog.String("fallback", c.Fallback))
	}
}

// nameList joins names for a log line, at most maxListed of them.
func nameList(names []string) string {
	const maxListed = 20
	if len(names) <= maxListed {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:maxListed], ", "), len(names)-maxListed)
}

// AssignFallback gives every event without a category the fallback category
// and, if that one is family-friendly, the attribute. An empty category or
// one of spaces only counts as none; blank entries in Categories are removed,
// none are added. Without a Fallback (the zero Config) it does nothing.
//
// It belongs behind everything that treats "no category" specially: the
// source filters, categoryRules and the merge, which takes a category from
// another source for an event that has none.
func (c Config) AssignFallback(events []model.Event) {
	if c.Fallback == "" {
		return
	}
	for i := range events {
		e := &events[i]
		e.Categories = slices.DeleteFunc(e.Categories, isBlank)
		if len(e.Categories) == 0 {
			e.Categories = nil
		}
		if !isBlank(e.Category) {
			continue
		}
		e.Category = c.Fallback
		if c.FamilyFriendly[c.Fallback] {
			e.FamilyFriendly = true
		}
	}
}

// ClearFallback undoes AssignFallback on events read back from an earlier
// data/events.json, so that the merge sees them without a category again. A
// category a source gave is also listed in Categories and stays.
func (c Config) ClearFallback(events []model.Event) {
	for i := range events {
		e := &events[i]
		if e.Category == c.Fallback && len(e.Categories) == 0 {
			e.Category = ""
		}
	}
}

func isBlank(name string) bool { return strings.TrimSpace(name) == "" }
