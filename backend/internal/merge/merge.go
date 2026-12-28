// Package merge joins the copies of one event: repeats within a source
// (Dedupe), the same event from several sources (AcrossSources) and,
// opt-in, differently worded titles (Fuzzy). It also derives the public
// ids (MatchKey, EventID) and keeps the ids of merged events as aliases.
package merge

import (
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strings"

	"openlitfass/backend/internal/langtag"
	"openlitfass/backend/internal/model"
)

// Cross-source de-duplication.
//
// The same real-world event can come from several sources - the venue's
// own feed and an aggregator calendar. Events are matched by a
// source-independent key: date + start time + normalised title. The venue
// is deliberately not part of the key, because every source names it
// differently ("Beispiel-Kulturzentrum" vs "Bürgerhaus Beispiel-Kulturzentrum");
// instead, two events whose addresses carry different postcodes are never
// merged.
//
// Matching is exact on the normalised key: reworded titles ("Kiezchor:
// Weihnachtskonzert" vs "Weihnachtskonzert des Kiezchors") are only
// recognised by the opt-in fuzzy stage (see fuzzy.go).

var zipRe = regexp.MustCompile(`\b\d{5}\b`)

// MatchKey is the source-independent identity of an event.
func MatchKey(e model.Event) string {
	return e.Date + "|" + e.StartTime + "|" + model.NormalizeTitle(e.Title)
}

// zipOf returns the first 5-digit postcode in the event's address or place
// name, or "".
func zipOf(e model.Event) string {
	if z := zipRe.FindString(e.Location.Address); z != "" {
		return z
	}
	return zipRe.FindString(e.Location.Name)
}

// EventID derives the public id from the match key: a short readable slug
// of the title plus a hash, e.g. "tanztee-fuer-alle-3f9a1b2c". Being
// source-independent, it stays the same when an event later also arrives
// from a second source, so shared links and saved stars keep working.
func EventID(key, title string) string {
	sum := sha256.Sum256([]byte(key))
	words := strings.Fields(model.NormalizeTitle(title))
	if len(words) > 5 {
		words = words[:5]
	}
	slug := strings.Join(words, "-")
	if len(slug) > 40 {
		slug = strings.TrimRight(slug[:40], "-")
	}
	if slug == "" {
		slug = "termin"
	}
	return slug + "-" + hex.EncodeToString(sum[:])[:8]
}

// AcrossSources merges events from different sources that share a
// MatchKey (and don't have conflicting postcodes). The event from the
// source with the highest priority wins; empty fields are filled from the
// others; Sources lists all contributing sources, winner first. Events
// from the same source are never merged with each other here (Dedupe
// already handled same-source repeats; equal keys within one source are
// genuinely different events, e.g. two rooms).
//
//nolint:gocognit // accepted: over the size or complexity limit, split when next changed
func AcrossSources(events []model.Event, priority map[string]int) []model.Event {
	byKey := map[string][]int{}
	var order []string
	for i, e := range events {
		k := MatchKey(e)
		if _, ok := byKey[k]; !ok {
			order = append(order, k)
		}
		byKey[k] = append(byKey[k], i)
	}

	out := make([]model.Event, 0, len(events))
	for _, k := range order {
		group := byKey[k]
		if len(group) == 1 {
			e := events[group[0]]
			e.Sources = []string{e.Source.Name}
			out = append(out, e)
			continue
		}
		// Rank by priority (higher first), then source name for stable output.
		sort.SliceStable(group, func(a, b int) bool {
			ea, eb := events[group[a]], events[group[b]]
			pa, pb := priority[ea.Source.Name], priority[eb.Source.Name]
			if pa != pb {
				return pa > pb
			}
			return ea.Source.Name < eb.Source.Name
		})
		// Greedy clustering: each event joins the first cluster from another
		// source with a compatible postcode, else starts its own.
		var clusters [][]model.Event
		for _, idx := range group {
			e := events[idx]
			placed := false
			for c := range clusters {
				if canMerge(clusters[c], e) {
					clusters[c] = append(clusters[c], e)
					placed = true
					break
				}
			}
			if !placed {
				clusters = append(clusters, []model.Event{e})
			}
		}
		for _, c := range clusters {
			out = append(out, mergeCluster(c))
		}
	}
	return out
}

func canMerge(cluster []model.Event, e model.Event) bool {
	for _, m := range cluster {
		if m.Source.Name == e.Source.Name {
			return false
		}
		if za, zb := zipOf(m), zipOf(e); za != "" && zb != "" && za != zb {
			return false
		}
	}
	return true
}

// mergeCluster returns cluster[0] (the winner) with gaps filled from the
// others (see fillGaps).
func mergeCluster(cluster []model.Event) model.Event {
	m := cluster[0]
	for _, e := range cluster {
		m.Sources = append(m.Sources, e.Source.Name)
	}
	for _, e := range cluster[1:] {
		takeInboxID(&m, e)
		fillGaps(&m, e)
		m.Aliases = append(m.Aliases, e.Aliases...)
	}
	return m
}

// takeInboxID gives m the id of e if e is or contains an inbox event, also
// when another source wins the merge: the id from the file name is the one
// that does not change. The id m would have had stays as an alias.
func takeInboxID(m *model.Event, e model.Event) {
	if e.ID == "" || e.ID == m.ID || !hasInbox(e) {
		return
	}
	m.Aliases = append(m.Aliases, publicID(*m))
	m.ID = e.ID
}

// hasInbox reports whether e is an inbox event or was merged with one.
func hasInbox(e model.Event) bool {
	return e.Source.Name == "inbox" || slices.Contains(e.Sources, "inbox")
}

// fillGaps fills m's empty fields from e. Imported stays only if every
// source took the event over from another instance. A cancellation reported by any
// source wins: better to warn than to send people to an event that
// doesn't happen.
func fillGaps(m *model.Event, e model.Event) {
	fillTranslations(m, e)
	fillDescription(m, e)
	if m.URL == "" {
		m.URL = e.URL
	}
	if m.Organizer == "" {
		m.Organizer = e.Organizer
	}
	if m.Image == "" {
		m.Image = e.Image
	}
	if m.AssumedDuration == 0 {
		m.AssumedDuration = e.AssumedDuration
	}
	if m.EndTime == "" {
		m.EndTime = e.EndTime
	}
	if m.Location.Address == "" {
		m.Location.Address = e.Location.Address
	}
	if m.Location.Name == "" {
		m.Location.Name = e.Location.Name
	}
	if m.Place == "" {
		m.Place = e.Place
	}
	if m.Category == "" || m.Category == "Unkategorisiert" {
		if e.Category != "" {
			m.Category = e.Category
			m.Categories = e.Categories
		}
	}
	if !m.Price.Known() {
		m.Price = e.Price
	}
	m.TicketRequired = m.TicketRequired || e.TicketRequired
	m.RegistrationRequired = m.RegistrationRequired || e.RegistrationRequired
	m.FamilyFriendly = m.FamilyFriendly || e.FamilyFriendly
	m.Cancelled = m.Cancelled || e.Cancelled
	m.Postponed = m.Postponed || e.Postponed
	m.SoldOut = m.SoldOut || e.SoldOut
	m.Imported = m.Imported && e.Imported
}

// fillDescription gives m the description of e if it has none. If both have one
// in different languages, that of e is the translation of m.
func fillDescription(m *model.Event, e model.Event) {
	if e.Description == "" {
		return
	}
	lang := e.LanguageOfDescription()
	if m.Description == "" {
		m.Description = e.Description
		if !langtag.Same(lang, m.Language) {
			m.DescriptionLanguage = lang
		}
		return
	}
	base := langtag.Base(lang)
	if t := m.Translations[base]; t.Description == "" && !langtag.Same(lang, m.LanguageOfDescription()) {
		t.Description = e.Description
		all := maps.Clone(m.Translations) // copies of an event share the map
		if all == nil {
			all = map[string]model.Translation{}
		}
		all[base] = t
		m.Translations = all
	}
}

// fillTranslations gives m the translations of e it lacks. Call it before the
// gaps of m are filled: a description m takes from e brings its translation.
// m needs none in its own language, except for such a description.
func fillTranslations(m *model.Event, e model.Event) {
	if len(e.Translations) == 0 {
		return
	}
	all := maps.Clone(m.Translations) // copies of an event share the map
	if all == nil {
		all = map[string]model.Translation{}
	}
	for lang, t := range e.Translations {
		if langtag.Same(lang, m.Language) {
			t.Title, t.URL = "", ""
			if m.Description != "" && langtag.Same(lang, m.LanguageOfDescription()) || t.Description == "" {
				continue
			}
		}
		have, ok := all[lang]
		switch {
		case !ok:
			if m.URL != "" && m.URL != e.URL {
				t.URL = "" // the link stays that of m
			}
			all[lang] = t
		case have.Description == "" && m.Description == "":
			have.Description = t.Description
			all[lang] = have
		}
	}
	m.Translations = all
}

// Dedupe merges events sharing the same (source name, source id), keeping
// whichever copy has the most recent LastSeen. Order of first appearance is
// preserved for events that don't collide.
func Dedupe(events []model.Event) []model.Event {
	latest := make(map[string]model.Event, len(events))
	order := make([]string, 0, len(events))
	for _, e := range events {
		key := e.Source.Name + "|" + e.Source.SourceID
		existing, ok := latest[key]
		if !ok {
			order = append(order, key)
			latest[key] = e
			continue
		}
		if e.LastSeen.After(existing.LastSeen) {
			latest[key] = e
		}
	}
	result := make([]model.Event, 0, len(order))
	for _, key := range order {
		result = append(result, latest[key])
	}
	return result
}
