package merge

import (
	"regexp"
	"sort"
	"strings"

	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/textclean"
)

// Fuzzy cross-source merge (instance.json "Fuzzy", off by default).
//
// Runs after the exact merge, only between events with the same date and
// start time from different sources, and never across conflicting
// postcodes. Two events count as the same when, after normalising their
// titles to significant words (see titleWords):
//
//  1. one title's words appear as a contiguous run in the other's and the
//     shorter has at least two words ("Hänsel und Gretel" in "Hänsel und
//     Gretel: Kaisersaal-Spezial"), or
//  2. they share at least two words and their Jaccard similarity is at
//     least fuzzyJaccard ("Kiezchor: Weihnachtskonzert" vs
//     "Weihnachtskonzert des Kiezchors"), or
//  3. they share at least one word and the location positively agrees:
//     same postcode, same place reference or one location name contains
//     the other ("Konzert Kirchenmusik der Universität" vs "Frühbarocke
//     Kirchenmusik" in the same church).
//
// A pair is dropped when either event also matches another event from
// one of the other's sources in the same slot: an ambiguous match keeps
// both as they are - a duplicate is better than a lost event.
//
// The ids the merged-away events would have had are kept in Aliases, so
// links and saved stars pointing to them keep working.

const fuzzyJaccard = 0.5

// stopWords carry no identity: articles, prepositions, conjunctions.
var stopWords = setOf("der", "die", "das", "den", "dem", "des", "ein", "eine", "einer", "eines", "einem", "einen",
	"und", "oder", "mit", "im", "in", "am", "an", "auf", "aus", "bei", "fuer", "von", "vom", "zu", "zum", "zur",
	"the", "and", "of", "a", "an", "for", "with")

// genericWords name the kind of event, which sources add or leave out at
// will ("Konzert: …", "Premiere: …").
var genericWords = setOf("konzert", "premiere", "lesung", "theater", "kino", "film", "vortrag", "ausstellung",
	"workshop", "party", "wiederaufnahme", "zusatztermin", "veranstaltung", "spezial", "special")

func setOf(words ...string) map[string]bool {
	m := make(map[string]bool, len(words))
	for _, w := range words {
		m[w] = true
	}
	return m
}

// titleWords returns the significant words of a title in order: normalised
// (model.NormalizeTitle), without stop words and generic words, with a plural or
// genitive "s" dropped from longer words ("Kiezchors" -> "kiezchor").
func titleWords(title string) []string {
	var out []string
	for _, w := range strings.Fields(model.NormalizeTitle(title)) {
		if stopWords[w] || genericWords[w] {
			continue
		}
		if len(w) > 4 && strings.HasSuffix(w, "s") {
			w = strings.TrimSuffix(w, "s")
		}
		if len(w) < 2 {
			continue
		}
		out = append(out, w)
	}
	return out
}

// containsRun reports whether short appears as a contiguous run in long.
func containsRun(long, short []string) bool {
	if len(short) == 0 || len(short) > len(long) {
		return false
	}
	for i := 0; i+len(short) <= len(long); i++ {
		match := true
		for j := range short {
			if long[i+j] != short[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func overlap(a, b []string) (shared int, jaccard float64) {
	sa, sb := setOf(a...), setOf(b...)
	for w := range sa {
		if sb[w] {
			shared++
		}
	}
	union := len(sa) + len(sb) - shared
	if union == 0 {
		return 0, 0
	}
	return shared, float64(shared) / float64(union)
}

// sameLocation reports whether two events positively share a location.
// Unknown locations never agree.
func sameLocation(a, b model.Event) bool {
	if za, zb := zipOf(a), zipOf(b); za != "" && za == zb {
		return true
	}
	if a.Place != "" && a.Place == b.Place {
		return true
	}
	na, nb := model.NormalizeTitle(a.Location.Name), model.NormalizeTitle(b.Location.Name)
	if len(na) > len(nb) {
		na, nb = nb, na
	}
	return len(na) >= 4 && strings.Contains(" "+nb+" ", " "+na+" ")
}

// fuzzyTier says how strongly two titles match: 1 or 2 match on the titles
// alone, 3 only with sameLocation, 0 not at all.
func fuzzyTier(a, b model.Event) int {
	wa, wb := titleWords(a.Title), titleWords(b.Title)
	if len(wa) > len(wb) {
		wa, wb = wb, wa
	}
	shared, jaccard := overlap(wa, wb)
	switch {
	case shared == 0:
		return 0
	case len(wa) >= 2 && containsRun(wb, wa):
		return 1
	case shared >= 2 && jaccard >= fuzzyJaccard:
		return 2
	case sameLocation(a, b):
		return 3
	}
	return 0
}

func sharesSource(a, b model.Event) bool {
	for _, x := range a.Sources {
		for _, y := range b.Sources {
			if x == y {
				return true
			}
		}
	}
	return false
}

func zipConflict(a, b model.Event) bool {
	za, zb := zipOf(a), zipOf(b)
	return za != "" && zb != "" && za != zb
}

// publicID is the id an event is (or would be) published under on its own.
func publicID(e model.Event) string {
	if e.ID != "" {
		return e.ID
	}
	return EventID(MatchKey(e), e.Title)
}

// Fuzzy merges the output of the exact stage (every event has its
// Sources set) as described above.
//
//nolint:funlen,gocognit // existing code over the size and complexity limits, reduced on its next change (#238)
func Fuzzy(events []model.Event, priority map[string]int) []model.Event {
	slots := map[string][]int{}
	for i, e := range events {
		k := e.Date + "|" + e.StartTime
		slots[k] = append(slots[k], i)
	}

	group := make([]int, len(events)) // union-find parent
	for i := range group {
		group[i] = i
	}
	var find func(int) int
	find = func(i int) int {
		if group[i] != i {
			group[i] = find(group[i])
		}
		return group[i]
	}
	members := map[int][]int{}

	keys := make([]string, 0, len(slots))
	for k := range slots {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		idx := slots[k]
		if len(idx) < 2 {
			continue
		}
		type pair struct{ a, b, tier int }
		var pairs []pair
		matches := map[int][]int{}
		for x := 0; x < len(idx); x++ {
			for y := x + 1; y < len(idx); y++ {
				a, b := idx[x], idx[y]
				ea, eb := events[a], events[b]
				if sharesSource(ea, eb) || zipConflict(ea, eb) {
					continue
				}
				if t := fuzzyTier(ea, eb); t > 0 {
					pairs = append(pairs, pair{a, b, t})
					matches[a] = append(matches[a], b)
					matches[b] = append(matches[b], a)
				}
			}
		}
		ambiguous := func(a, b int) bool {
			for _, c := range matches[a] {
				if c != b && sharesSource(events[c], events[b]) {
					return true
				}
			}
			return false
		}
		sort.SliceStable(pairs, func(i, j int) bool { return pairs[i].tier < pairs[j].tier })
		for _, p := range pairs {
			if ambiguous(p.a, p.b) || ambiguous(p.b, p.a) {
				continue
			}
			ga, gb := find(p.a), find(p.b)
			if ga == gb || !groupsCompatible(events, groupOf(members, ga), groupOf(members, gb)) {
				continue
			}
			group[gb] = ga
			members[ga] = append(groupOf(members, ga), groupOf(members, gb)...)
			delete(members, gb)
		}
	}

	out := make([]model.Event, 0, len(events))
	for i := range events {
		if find(i) != i {
			continue
		}
		g := groupOf(members, i)
		if len(g) == 1 {
			out = append(out, events[i])
			continue
		}
		out = append(out, foldGroup(events, g, priority))
	}
	return out
}

func groupOf(members map[int][]int, root int) []int {
	if m, ok := members[root]; ok {
		return m
	}
	return []int{root}
}

func groupsCompatible(events []model.Event, a, b []int) bool {
	for _, x := range a {
		for _, y := range b {
			if sharesSource(events[x], events[y]) || zipConflict(events[x], events[y]) {
				return false
			}
		}
	}
	return true
}

// foldGroup merges a fuzzy group: the member from the highest-priority
// source wins, the others fill its gaps and contribute their sources and
// their ids as aliases.
func foldGroup(events []model.Event, g []int, priority map[string]int) model.Event {
	ms := make([]model.Event, len(g))
	for i, idx := range g {
		ms[i] = events[idx]
	}
	sort.SliceStable(ms, func(a, b int) bool {
		pa, pb := priority[ms[a].Source.Name], priority[ms[b].Source.Name]
		if pa != pb {
			return pa > pb
		}
		return ms[a].Source.Name < ms[b].Source.Name
	})
	m := ms[0]
	m.Sources = append([]string(nil), m.Sources...)
	m.Aliases = append([]string(nil), m.Aliases...)
	for _, e := range ms[1:] {
		takeInboxID(&m, e)
		fillGaps(&m, e)
		m.Sources = append(m.Sources, e.Sources...)
		m.Aliases = append(m.Aliases, publicID(e))
		m.Aliases = append(m.Aliases, e.Aliases...)
	}
	return m
}

// validAlias matches ids usable as link anchor and file name (the same
// rule as the static event pages, site.validPageID).
var validAlias = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,150}(@[0-9]{4}-[0-9]{2}-[0-9]{2})?$`)

// CleanAliases keeps the aliases that can lead to their event: sorted,
// without duplicates and without ids that are an event's own id (which
// wins) or not usable in a link or file name.
func CleanAliases(events []model.Event) {
	primary := make(map[string]bool, len(events))
	for _, e := range events {
		primary[e.ID] = true
	}
	claimed := map[string]bool{}
	for i := range events {
		e := &events[i]
		var keep []string
		for _, a := range e.Aliases {
			a = textclean.SingleLine(a)
			if primary[a] || claimed[a] || !validAlias.MatchString(a) {
				continue
			}
			claimed[a] = true
			keep = append(keep, a)
		}
		sort.Strings(keep)
		e.Aliases = keep
	}
}

// KeepPreviousIDs adds to each event the id and aliases of the event it
// continues from the previous run (prev, data/events.json), so that no id
// once published for an upcoming event goes missing when the winner of a
// fuzzy merge changes - for instance because the winning source no longer
// lists the event. An event continues a previous one on the same date when
// its id or one of its aliases was that one's id or one of its aliases. An
// event with an inbox part also continues the one published under its
// EventID: that was the id of inbox events up to 0.14, and of an event a
// feed listed before its inbox file was added.
// Aliases live as long as their event; CleanAliases drops those that have
// become another event's own id.
func KeepPreviousIDs(events, prev []model.Event) {
	if len(prev) == 0 {
		return
	}
	byID := map[string][]int{}
	for i, p := range prev {
		for _, id := range append([]string{p.ID}, p.Aliases...) {
			if id != "" {
				k := p.Date + "|" + id
				byID[k] = append(byID[k], i)
			}
		}
	}
	for i := range events {
		e := &events[i]
		seen := map[int]bool{}
		var add []string
		ids := append([]string{e.ID}, e.Aliases...)
		if hasInbox(*e) {
			ids = append(ids, EventID(MatchKey(*e), e.Title))
		}
		for _, id := range ids {
			for _, j := range byID[e.Date+"|"+id] {
				if seen[j] {
					continue
				}
				seen[j] = true
				add = append(add, prev[j].ID)
				add = append(add, prev[j].Aliases...)
			}
		}
		e.Aliases = append(e.Aliases, add...)
	}
}
