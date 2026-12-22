package sources

import (
	"context"
	"strings"
	"testing"
	"time"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/model"
)

func TestCommonFiltersCategoryMap(t *testing.T) {
	t.Parallel()
	cfg := config.SourceConfig{
		CategoryMap: map[string]string{"Kino": "Kultur", "kurs": "Kultur"},
		Categories:  []string{"Kultur"},
		DaysAhead:   30,
	}
	evs := []model.Event{
		{Title: "film", Category: "Kino", Date: day(1)},
		{Title: "kurs", Category: "Kurs", Date: day(2)},     // key matched case-insensitively
		{Title: "sport", Category: "Sport", Date: day(3)},   // not in allowlist after mapping
		{Title: "old", Category: "Kino", Date: day(-1)},     // past
		{Title: "far", Category: "Kino", Date: day(45)},     // beyond window
		{Title: "direct", Category: "Kultur", Date: day(4)}, // already our vocabulary
	}
	got := applyCommonFilters(evs, cfg)
	want := []string{"film", "kurs", "direct"}
	if len(got) != len(want) {
		t.Fatalf("got %d events, want %d: %+v", len(got), len(want), got)
	}
	for i, e := range got {
		if e.Title != want[i] || e.Category != "Kultur" {
			t.Errorf("event %d = %s/%s, want %s/Kultur", i, e.Title, e.Category, want[i])
		}
	}
}

func TestMarkCancelledByTitle(t *testing.T) {
	t.Parallel()
	tests := []struct {
		title     string
		cancelled bool
	}{
		{"ABGESAGT: Lesung im Hof", true},
		{"Abgesagt! Konzert", true},
		{"+++ Entfällt +++ Repair-Café", true},
		{"[abgesagt] Flohmarkt", true},
		{"Konzert (abgesagt)", true},
		{"Konzert – ABGESAGT", true},
		{"Kinderdisco - fällt aus!", true},
		{"ENTFÄLLT - Tanztee für alle", true},
		{"ABGESAGT Sommerfest", true},
		{"Cancelled: Jazz Night", true},
		{"Neu-Zeit: Dr. Neu trifft Gabriele Gysi [VERSCHOBEN!]", true}, // old slot of a postponed event
		{"Lesung (verschoben)", true},
		// not interpreted
		{"SONNTAGSSCHÖN [Achtung: Terminverschiebung!]", false},
		{"FIL - MIT NEUER SHOW - AUSVERKAUFT!", false},
		{"Rudelsingen [AUSVERKAUFT!]", false},
		{"Talkshow [ZUSATZTERMIN]", false},
		{"Abgesagt – ein Theaterstück über Absagen", false},
		{"Die abgesagte Party", false},
		{"Das verschobene Fest", false},
		{"Lesung", false},
	}
	for _, tt := range tests {
		e := model.Event{Title: tt.title}
		markCancelledByTitle(&e)
		if e.Cancelled != tt.cancelled {
			t.Errorf("%q -> cancelled=%v, want %v", tt.title, e.Cancelled, tt.cancelled)
		}
		if e.Title != tt.title {
			t.Errorf("title must stay unchanged: %q -> %q", tt.title, e.Title)
		}
	}
}

func TestCommonFiltersSourcePlace(t *testing.T) {
	t.Parallel()
	// Arrange
	cfg := config.SourceConfig{Place: "brotfabrik"}
	evs := []model.Event{
		{Title: "own venue", Date: day(1)},
		{Title: "other venue", Date: day(1), Place: "brotfabrik:7"},
	}

	// Act
	got := applyCommonFilters(evs, cfg)

	// Assert
	if got[0].Place != "brotfabrik" || got[1].Place != "brotfabrik:7" {
		t.Errorf("places = %q, %q", got[0].Place, got[1].Place)
	}
}

func TestMarkCancelledByTitlePostponed(t *testing.T) {
	t.Parallel()
	tests := []struct {
		title     string
		postponed bool
	}{
		{"Neu-Zeit: Dr. Neu trifft Gabriele Gysi [VERSCHOBEN!]", true},
		{"Lesung (verschoben)", true},
		{"VERSCHOBEN - Sommerfest", true},
		{"Postponed: Jazz Night", true},
		{"ABGESAGT: Lesung im Hof", false},
		{"Das verschobene Fest", false},
	}
	for _, tt := range tests {
		e := model.Event{Title: tt.title}

		markCancelledByTitle(&e)

		if e.Postponed != tt.postponed {
			t.Errorf("%q -> postponed=%v, want %v", tt.title, e.Postponed, tt.postponed)
		}
		if e.Postponed && !e.Cancelled {
			t.Errorf("%q: postponed without cancelled", tt.title)
		}
	}
}

func TestFilterEventsPostponedImpliesCancelled(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, testLoc)
	events := []model.Event{{Title: "Konzert", Date: "2026-12-20", Postponed: true}}

	kept, err := filterEvents(events, config.SourceConfig{Name: "s"}, fixedClock(now), nil)
	if err != nil {
		t.Fatal(err)
	}

	if len(kept) != 1 || !kept[0].Cancelled {
		t.Errorf("postponed event should be kept and cancelled: %+v", kept)
	}
}

func TestCommonFiltersIncludeExclude(t *testing.T) {
	t.Parallel()
	cfg := config.SourceConfig{
		Name:    "t",
		Include: []config.MatchRule{{Field: "location", Regex: `(?i)weißensee|1308[68]`}},
		Exclude: []config.MatchRule{{Field: "title", Regex: `(?i)bewerbung`}},
	}
	evs := []model.Event{
		{Title: "Ausstellung", Date: day(1), Location: model.Location{Name: "Kunsthalle", Address: "Bühringstraße 20, 13086 Berlin"}},
		{Title: "Film", Date: day(1), Location: model.Location{Name: "Kinemathek", Address: "Mauerstraße 79, 10117 Berlin"}},
		{Title: "Ohne Ort", Date: day(1)},
		{Title: "Bewerbungsfrist", Date: day(1), Location: model.Location{Name: "Campus Weißensee"}},
	}
	got := applyCommonFilters(evs, cfg)
	if len(got) != 1 || got[0].Title != "Ausstellung" {
		t.Errorf("kept %+v, want only Ausstellung", got)
	}

	// A rule with an unknown field is skipped; an include list without valid rules keeps all.
	bad := config.SourceConfig{Name: "t", Include: []config.MatchRule{{Field: "ort", Regex: "x"}}}
	if got := applyCommonFilters(evs, bad); len(got) != len(evs) {
		t.Errorf("include rule with unknown field: kept %d of %d", len(got), len(evs))
	}
}

func TestCommonFiltersCategoryList(t *testing.T) {
	t.Parallel()
	// Arrange
	cfg := config.SourceConfig{
		Name:              "t",
		CategorySeparator: ", ",
		CategoryMap:       map[string]string{"Führungen & Touren": "Führungen", "Konzert": "Musik"},
		CategoryFilter: &config.CategoryFilter{
			Deny:    []string{"ausstellung"},
			Allow:   []string{"Führungen & Touren"},
			Exclude: []string{"Ausstellung"},
		},
		CategoryAttributes: map[string]config.CategoryAttributes{"kinder": {FamilyFriendly: true}},
	}
	evs := []model.Event{
		{Title: "exhibition", Category: "Ausstellung", Date: day(1)},
		{Title: "exhibition tour", Category: "Ausstellung, Führungen & Touren", Date: day(1)},
		{Title: "party", Category: "Tanz,Party & Disco, Konzert", Date: day(1)},
		{Title: "kids", Category: "Kinder, Theater, Kinder", Date: day(1)},
		{Title: "none", Date: day(1)},
	}

	// Act
	got := applyCommonFilters(evs, cfg)

	// Assert
	want := []struct {
		title, main, list string
		family            bool
	}{
		{"exhibition tour", "Führungen", "Führungen", false},
		{"party", "Musik", "Tanz,Party & Disco|Musik", false},
		{"kids", "Kinder", "Kinder|Theater", true},
		{"none", "", "", false},
	}
	if len(got) != len(want) {
		t.Fatalf("kept %+v, want %d events", got, len(want))
	}
	for i, w := range want {
		e := got[i]
		if e.Title != w.title || e.Category != w.main || strings.Join(e.Categories, "|") != w.list || e.FamilyFriendly != w.family {
			t.Errorf("event %d = %q %q %v family=%v, want %q %q %q family=%v",
				i, e.Title, e.Category, e.Categories, e.FamilyFriendly, w.title, w.main, w.list, w.family)
		}
	}
}

func TestCommonFiltersCategoryRules(t *testing.T) {
	t.Parallel()
	cfg := config.SourceConfig{
		Name:        "t",
		CategoryMap: map[string]string{"Extra": "Unkategorisiert", "Bühne": "Kultur"},
		CategoryRules: []config.CategoryRule{
			{Field: "title", Regex: `(?i)workshop|bastel`, Category: "Mitmachen"},
			{Field: "title", Regex: `(?i)(advents|floh)markt\b`, Category: "Markt"},
			{Field: "title", Regex: `(?i)\b(stadt)?führung(en)?\b|rundgang`, Category: "Führungen"},
			{Field: "category", Regex: `^Kultur$`, Category: "Bühne & Kultur"},
		},
		Categories: []string{"Mitmachen", "Markt", "Führungen", "Unkategorisiert", "Bühne & Kultur"},
	}
	evs := []model.Event{
		{Title: "Aquarell-Workshop", Category: "Extra", Date: day(1)},
		{Title: "Flohmarkt am Hafen", Category: "Extra", Date: day(1)},
		{Title: "Stadtführung", Category: "Extra", Date: day(1)},
		{Title: "Aufführung: Faust", Category: "Extra", Date: day(1)},
		{Title: "Konzert", Category: "Bühne", Date: day(1)},
		{Title: "Bastelnachmittag", Category: "Sport", Date: day(1)},
	}

	got := applyCommonFilters(evs, cfg)

	want := []string{"Mitmachen", "Markt", "Führungen", "Unkategorisiert", "Bühne & Kultur", "Mitmachen"}
	if len(got) != len(want) {
		t.Fatalf("kept %d events (%+v), want %d", len(got), got, len(want))
	}
	for i, w := range want {
		if got[i].Category != w {
			t.Errorf("%q: category %q, want %q", got[i].Title, got[i].Category, w)
		}
	}
}

func TestCommonFiltersCategoryFilterIncludeAndEmpty(t *testing.T) {
	t.Parallel()
	// Arrange
	cfg := config.SourceConfig{
		Name:              "t",
		CategorySeparator: ", ",
		CategoryFilter:    &config.CategoryFilter{Include: []string{"Lesung"}},
	}
	evs := []model.Event{
		{Title: "reading", Category: "Bühne, Lesung", Date: day(1)},
		{Title: "stage", Category: "Bühne", Date: day(1)},
	}

	// Act
	kept := applyCommonFilters(evs, cfg)
	cfg.CategoryFilter.Deny = []string{""}
	denied := applyCommonFilters(evs, cfg)

	// Assert
	if len(kept) != 2 || kept[0].Category != "Lesung" || kept[1].Category != "" || kept[1].Categories != nil {
		t.Errorf("include: kept %+v, want reading/Lesung and stage without category", kept)
	}
	if len(denied) != 2 {
		t.Errorf(`deny "" drops events the source gave no category, not ones include emptied: kept %+v`, denied)
	}
	none := applyCommonFilters([]model.Event{{Title: "none", Date: day(1)}}, cfg)
	if len(none) != 0 {
		t.Errorf(`deny "": kept %+v, want the event without categories dropped`, none)
	}
}

func TestCommonFiltersWithoutSeparatorKeepsOneCategory(t *testing.T) {
	t.Parallel()
	// Arrange
	cfg := config.SourceConfig{Name: "t", CategoryMap: map[string]string{"kino": "Kultur"}}
	evs := []model.Event{
		{Title: "film", Category: "Kino", Date: day(1)},
		{Title: "list", Category: "A, B", Date: day(1)},
	}

	// Act
	got := applyCommonFilters(evs, cfg)

	// Assert
	if got[0].Category != "Kultur" || strings.Join(got[0].Categories, "|") != "Kultur" {
		t.Errorf("film = %q %v, want Kultur [Kultur]", got[0].Category, got[0].Categories)
	}
	if got[1].Category != "A, B" || len(got[1].Categories) != 1 {
		t.Errorf("list = %q %v, want the value kept whole", got[1].Category, got[1].Categories)
	}
}

func TestCommonFiltersTownFromLocationName(t *testing.T) {
	t.Parallel()
	// Arrange
	cfg := config.SourceConfig{Name: "t", Include: []config.MatchRule{{Field: "location", Regex: `(?i),\s*Stralsund\s*$`}}}
	evs := []model.Event{
		{Title: "in town", Date: day(1), Location: model.Location{Name: "Theater Vorpommern, Stralsund"}},
		{Title: "venue name only", Date: day(1), Location: model.Location{Name: "Stralsund-Halle, Greifswald"}},
	}

	// Act
	got := applyCommonFilters(evs, cfg)

	// Assert
	if len(got) != 1 || got[0].Title != "in town" {
		t.Errorf("kept %+v, want only the event whose town is Stralsund", got)
	}
}

func TestCommonFiltersCategoryRulesFirstMatchAndFilters(t *testing.T) {
	t.Parallel()
	cfg := config.SourceConfig{
		Name: "t",
		CategoryRules: []config.CategoryRule{
			{Field: "category", Regex: `^Umland$`, Category: "Umland"},
			{Field: "title", Regex: `(?i)markt`, Category: "Markt"},
		},
		Exclude: []config.MatchRule{{Field: "category", Regex: `^Markt$`}},
	}
	evs := []model.Event{
		{Title: "Wochenmarkt", Category: "Umland", Date: day(1)},
		{Title: "Weihnachtsmarkt", Category: "Extra", Date: day(1)},
		{Title: "Lesung", Category: "Extra", Date: day(1)},
	}

	got := applyCommonFilters(evs, cfg)

	if len(got) != 2 || got[0].Category != "Umland" || got[1].Category != "Extra" {
		t.Errorf("kept %+v, want Wochenmarkt/Umland and Lesung/Extra", got)
	}
}

func TestCommonFiltersUnusableCategoryRulesSkipped(t *testing.T) {
	t.Parallel()
	cfg := config.SourceConfig{
		Name: "t",
		CategoryRules: []config.CategoryRule{
			{Field: "ort", Regex: "x", Category: "A"},
			{Field: "title", Regex: "x", Category: " "},
			{Field: "title", Regex: "x", Category: "C"},
		},
	}
	evs := []model.Event{{Title: "x", Category: "Extra", Date: day(1)}}

	got := applyCommonFilters(evs, cfg)

	if len(got) != 1 || got[0].Category != "C" {
		t.Errorf("kept %+v, want category C from the only usable rule", got)
	}
}

func TestKeptImage(t *testing.T) {
	t.Parallel()
	tests := []struct {
		raw     string
		allowed bool
		want    string
	}{
		{"https://example.org/a.jpg", true, "https://example.org/a.jpg"},
		{"  https://example.org/a b.jpg ", true, "https://example.org/a%20b.jpg"},
		{"https://example.org/a.jpg", false, ""},
		{"http://example.org/a.jpg", true, ""},
		{"/img/a.jpg", true, ""},
		{"data:image/png;base64,AAAA", true, ""},
		{"javascript:alert(1)", true, ""},
		{"https://user:pw@example.org/a.jpg", true, ""},
		{"https:///a.jpg", true, ""},
		{"", true, ""},
	}
	for _, tt := range tests {
		if got := keptImage(tt.raw, tt.allowed); got != tt.want {
			t.Errorf("keptImage(%q, %v) = %q, want %q", tt.raw, tt.allowed, got, tt.want)
		}
	}
}

func TestCommonFiltersDropImagesUnlessAllowed(t *testing.T) {
	t.Parallel()
	evs := []model.Event{{Title: "a", Date: day(1), Image: "https://example.org/a.jpg"}}

	if got := applyCommonFilters(evs, config.SourceConfig{}); got[0].Image != "" {
		t.Errorf("images off by default, got %q", got[0].Image)
	}
	if got := applyCommonFilters(evs, config.SourceConfig{Images: true}); got[0].Image != "https://example.org/a.jpg" {
		t.Errorf("images on: got %q", got[0].Image)
	}
}

// applyCommonFilters applies the filters of cfg as of testNow; the regexes of cfg
// must be valid.
func applyCommonFilters(events []model.Event, cfg config.SourceConfig) []model.Event {
	got, err := filterEvents(events, cfg, testClock, nil)
	if err != nil {
		panic(err)
	}
	return got
}

type stubSource227 struct{ calls int }

func (f *stubSource227) Name() string { return "t" }
func (f *stubSource227) Fetch(context.Context) ([]model.Event, error) {
	f.calls++
	return []model.Event{{Title: "x", Date: "2999-01-01"}}, nil
}

func TestCommonFiltersInvalidRegexFailsSource(t *testing.T) {
	t.Parallel()
	bad := "("
	tests := map[string]config.SourceConfig{
		"include":       {Name: "t", Include: []config.MatchRule{{Field: "title", Regex: bad}}},
		"exclude":       {Name: "t", Exclude: []config.MatchRule{{Field: "title", Regex: bad}}},
		"categoryRules": {Name: "t", CategoryRules: []config.CategoryRule{{Field: "title", Regex: bad, Category: "Musik"}}},
	}
	for kind, cfg := range tests {
		inner := &stubSource227{}
		_, err := withCommonFilters(inner, cfg, testClock, nil).Fetch(context.Background())
		if err == nil {
			t.Fatalf("%s: invalid regex did not fail the source", kind)
		}
		for _, want := range []string{`source "t"`, kind, `"("`, "missing closing )"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: error %q lacks %q", kind, err, want)
			}
		}
		if inner.calls != 0 {
			t.Errorf("%s: source fetched although its rules are invalid", kind)
		}
	}
}

// staticSource returns its events.
type staticSource []model.Event

func (s staticSource) Name() string                                 { return "static" }
func (s staticSource) Fetch(context.Context) ([]model.Event, error) { return s, nil }

// "Past" is decided by the clock in the instance timezone, also outside
// Berlin: 04:59 UTC is still 21 December in New York, 05:01 UTC is not.
func TestCommonFiltersDropPastAroundMidnightInInstanceZone(t *testing.T) {
	t.Parallel()
	newYork := mustLoadLocation("America/New_York")
	src := staticSource{{Title: "Spätfilm", Date: "2026-12-21", StartTime: "23:45"}, {Title: "Frühstück", Date: "2026-12-22"}}
	for name, tt := range map[string]struct {
		now  time.Time
		want int
	}{
		"before midnight": {time.Date(2026, 12, 22, 4, 59, 0, 0, time.UTC), 2},
		"after midnight":  {time.Date(2026, 12, 22, 5, 1, 0, 0, time.UTC), 1},
	} {
		t.Run(name, func(t *testing.T) {
			// Arrange
			filtered := withCommonFilters(src, config.SourceConfig{Name: "static"}, model.FixedClock(newYork, tt.now), nil)

			// Act
			kept, err := filtered.Fetch(context.Background())

			// Assert
			if err != nil {
				t.Fatal(err)
			}
			if len(kept) != tt.want {
				t.Errorf("kept %d events, want %d: %+v", len(kept), tt.want, kept)
			}
		})
	}
}
