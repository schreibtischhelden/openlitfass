package writer

import (
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"openlitfass/backend/internal/model"
)

// at builds an event with a location for the fuzzy tests.
func at(source, title, start, place, address string) model.Event {
	e := ev(source, title, "2030-12-20", start)
	e.Location = model.Location{Name: place, Address: address}
	return e
}

// runFuzzy runs the exact stage first, as WriteWith does.
func runFuzzy(events []model.Event, priority map[string]int) []model.Event {
	return fuzzyMerge(MergeAcrossSources(events, priority), priority)
}

func titlesOf(events []model.Event) []string {
	var out []string
	for _, e := range events {
		out = append(out, e.Title+" ["+strings.Join(e.Sources, ",")+"]")
	}
	sort.Strings(out)
	return out
}

func TestFuzzyMerge(t *testing.T) {
	const theater = "Theater Vorpommern, Robert-Blum-Straße 22, 17489 Greifswald"
	tests := []struct {
		name   string
		events []model.Event
		want   int // events after the merge
	}{
		// Examples from #64 (Greifswald: Kulturkalender, Theater Vorpommern, kirche-mv.de).
		{"suffix after colon", []model.Event{
			at("theater", "Hänsel und Gretel", "18:00", "Theater Vorpommern", theater),
			at("kulturkalender", "Hänsel und Gretel: Kaisersaal-Spezial", "18:00", "Kaisersaal", ""),
		}, 1},
		{"suffix after colon, two-word title", []model.Event{
			at("theater", "Sweeney Todd", "19:30", "Theater Vorpommern", theater),
			at("kulturkalender", "Sweeney Todd: Kaisersaal-Spezial", "19:30", "", ""),
		}, 1},
		{"one shared word in the same church", []model.Event{
			at("kirche-mv", "Frühbarocke Kirchenmusik", "17:00", "Dom St. Nikolai", "Domstraße 54, 17489 Greifswald"),
			at("kulturkalender", "Konzert Kirchenmusik der Universität", "17:00", "Dom St. Nikolai Greifswald", ""),
		}, 1},
		{"generic prefix and choir name", []model.Event{
			at("kirche-mv", "Weihnachtskonzert des Kammerchors", "16:00", "Marienkirche", "17489 Greifswald"),
			at("kulturkalender", "Konzert: Weihnachtskonzert", "16:00", "St. Marien", "Brüggstraße 35, 17489 Greifswald"),
		}, 1},
		{"reworded with genitive", []model.Event{
			at("venue", "Kiezchor: Weihnachtskonzert", "18:00", "", ""),
			at("aggregator", "Weihnachtskonzert des Kiezchors", "18:00", "", ""),
		}, 1},
		{"venue and two aggregators", []model.Event{
			at("theater", "Sweeney Todd", "19:30", "Theater Vorpommern", theater),
			at("kulturkalender", "Sweeney Todd: Kaisersaal-Spezial", "19:30", "", ""),
			at("stadt", "Premiere: Sweeney Todd", "19:30", "", ""),
		}, 1},

		// Must stay apart.
		{"same source, two rooms", []model.Event{
			at("fz", "Yoga am Abend", "18:00", "Raum 1", "13086 Berlin"),
			at("fz", "Yoga am Abend für Anfänger", "18:00", "Raum 2", "13086 Berlin"),
		}, 2},
		{"conflicting postcodes", []model.Event{
			at("a", "Kiezcafé im Hof", "16:00", "", "Pistoriusstraße 23, 13086 Berlin"),
			at("b", "Kiezcafé im Hof: Sommerfest", "16:00", "", "Musterweg 1, 10437 Berlin"),
		}, 2},
		{"one word, different churches without postcodes", []model.Event{
			at("a", "Weihnachtskonzert", "16:00", "Marienkirche", ""),
			at("b", "Weihnachtskonzert des Gospelchors", "16:00", "Jacobikirche", ""),
		}, 2},
		{"one word, location unknown", []model.Event{
			at("a", "Weihnachtskonzert", "16:00", "", ""),
			at("b", "Weihnachtskonzert des Gospelchors", "16:00", "", ""),
		}, 2},
		{"no shared word at the same place", []model.Event{
			at("a", "Tanztee", "15:00", "Peter Edel", "13088 Berlin"),
			at("b", "Lesung im Hof", "15:00", "Peter Edel", "13088 Berlin"),
		}, 2},
		{"different start times", []model.Event{
			at("theater", "Sweeney Todd", "19:30", "", ""),
			at("kulturkalender", "Sweeney Todd: Kaisersaal-Spezial", "20:00", "", ""),
		}, 2},
		{"only generic words shared", []model.Event{
			at("a", "Konzert: Jazz im Keller", "20:00", "Keller", ""),
			at("b", "Konzert: Orgelnacht", "20:00", "Keller", ""),
		}, 2},
		{"ambiguous: two candidates from one source", []model.Event{
			at("a", "Führung", "11:00", "Altstadt", "17489 Greifswald"),
			at("b", "Führung Altstadt", "11:00", "Altstadt", "17489 Greifswald"),
			at("b", "Führung Dom", "11:00", "Altstadt", "17489 Greifswald"),
		}, 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			got := runFuzzy(tt.events, nil)

			// Assert
			if len(got) != tt.want {
				t.Errorf("got %d events, want %d: %v", len(got), tt.want, titlesOf(got))
			}
			sources := 0
			for _, e := range got {
				sources += len(e.Sources)
			}
			if sources != len(tt.events) {
				t.Errorf("every input event must be kept or listed as a source: %d of %d", sources, len(tt.events))
			}
		})
	}
}

func TestFuzzyMergeWinnerAndAliases(t *testing.T) {
	// Arrange
	venue := at("theater", "Sweeney Todd", "19:30", "Theater Vorpommern", "")
	venue.URL = "https://theater.example/sweeney"
	agg := at("kulturkalender", "Sweeney Todd: Kaisersaal-Spezial", "19:30", "", "17489 Greifswald")
	agg.URL = "https://kultur.example/1"
	agg.Description = "Musical."
	aggID := EventID(MatchKey(agg), agg.Title)

	// Act
	got := runFuzzy([]model.Event{agg, venue}, map[string]int{"theater": 10})

	// Assert
	if len(got) != 1 {
		t.Fatalf("got %v", titlesOf(got))
	}
	m := got[0]
	if m.Title != "Sweeney Todd" || m.Source.Name != "theater" || m.URL != venue.URL {
		t.Errorf("higher priority source should win title, link and source: %+v", m)
	}
	if strings.Join(m.Sources, ",") != "theater,kulturkalender" {
		t.Errorf("sources = %v", m.Sources)
	}
	if m.Description != "Musical." || m.Location.Address != "17489 Greifswald" {
		t.Errorf("gaps not filled: %+v", m)
	}
	if len(m.Aliases) != 1 || m.Aliases[0] != aggID {
		t.Errorf("aliases = %v, want [%s]", m.Aliases, aggID)
	}
}

func TestWriteFuzzyMergeIsOptIn(t *testing.T) {
	d := time.Now().AddDate(0, 0, 3).Format("2006-01-02")
	events := func() []model.Event {
		a := ev("theater", "Hänsel und Gretel", d, "18:00")
		b := ev("kulturkalender", "Hänsel und Gretel: Kaisersaal-Spezial", d, "18:00")
		return []model.Event{a, b}
	}
	dir := t.TempDir()

	// Act
	off, err := WriteWith(filepath.Join(dir, "off.json"), events(), Options{Priority: map[string]int{"theater": 1}})
	if err != nil {
		t.Fatal(err)
	}
	on, err := WriteWith(filepath.Join(dir, "on.json"), events(), Options{Priority: map[string]int{"theater": 1}, FuzzyMerge: true})
	if err != nil {
		t.Fatal(err)
	}

	// Assert
	if len(off) != 2 {
		t.Fatalf("without fuzzyMerge both events stay: %v", titlesOf(off))
	}
	if len(on) != 1 {
		t.Fatalf("with fuzzyMerge they merge: %v", titlesOf(on))
	}
	ids := map[string]string{}
	for _, e := range off {
		ids[e.Source.Name] = e.ID
	}
	if on[0].ID != ids["theater"] {
		t.Errorf("merged id %q should be the winner's earlier id %q", on[0].ID, ids["theater"])
	}
	if len(on[0].Aliases) != 1 || on[0].Aliases[0] != ids["kulturkalender"] {
		t.Errorf("aliases %v should hold the merged-away id %q", on[0].Aliases, ids["kulturkalender"])
	}
}

func TestCleanAliases(t *testing.T) {
	// Arrange
	events := []model.Event{
		{ID: "a", Aliases: []string{"z", "b", "x", "x", "../boese", ""}},
		{ID: "b", Aliases: []string{"x", "y"}},
	}

	// Act
	cleanAliases(events)

	// Assert
	if got := strings.Join(events[0].Aliases, ","); got != "x,z" {
		t.Errorf("first aliases = %q, want x,z (no own ids, no duplicates, no unsafe ids)", got)
	}
	if got := strings.Join(events[1].Aliases, ","); got != "y" {
		t.Errorf("second aliases = %q, want y (an alias leads to one event only)", got)
	}
}

func TestCarriedAliasesSurvive(t *testing.T) {
	// Arrange: an event carried over from the previous run keeps its id
	// and aliases, and passes them on when the exact stage merges it.
	carried := ev("theater", "Sweeney Todd", "2030-12-20", "19:30")
	carried.ID = "sweeney-todd-11111111"
	carried.Aliases = []string{"sweeney-todd-kaisersaal-spezial-22222222"}
	agg := ev("kulturkalender", "Sweeney Todd", "2030-12-20", "19:30")

	// Act
	got := MergeAcrossSources([]model.Event{agg, carried}, map[string]int{"theater": 1})

	// Assert
	if len(got) != 1 || got[0].ID != carried.ID || len(got[0].Aliases) != 1 {
		t.Errorf("merged = %+v", got)
	}
}

func TestTitleWords(t *testing.T) {
	for in, want := range map[string]string{
		"Hänsel und Gretel: Kaisersaal-Spezial": "haensel gretel kaisersaal",
		"Konzert: Weihnachtskonzert":            "weihnachtskonzert",
		"Weihnachtskonzert des Kiezchors":       "weihnachtskonzert kiezchor",
		"Konzert Kirchenmusik der Universität":  "kirchenmusik universitaet",
		"Haus":                                  "haus",
	} {
		if got := strings.Join(titleWords(in), " "); got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
}

func TestWriteKeepsIDsWhenTheFuzzyMergeWinnerChanges(t *testing.T) {
	// Arrange
	d := time.Now().AddDate(0, 0, 3).Format("2006-01-02")
	venue := func() model.Event { return ev("theater", "Sweeney Todd", d, "19:30") }
	agg := func() model.Event { return ev("kulturkalender", "Sweeney Todd: Kaisersaal-Spezial", d, "19:30") }
	opts := Options{Priority: map[string]int{"theater": 10}, FuzzyMerge: true}
	path := filepath.Join(t.TempDir(), "events.json")
	run := func(prev []model.Event, events ...model.Event) model.Event {
		t.Helper()
		opts.Previous = prev
		got, err := WriteWith(path, events, opts)
		if err != nil || len(got) != 1 {
			t.Fatalf("WriteWith: %v, %d events", err, len(got))
		}
		return got[0]
	}
	venueID, aggID := EventID(MatchKey(venue()), venue().Title), EventID(MatchKey(agg()), agg().Title)

	// Act
	merged := run(nil, venue(), agg())
	dropped := run([]model.Event{merged}, agg())
	back := run([]model.Event{dropped}, venue(), agg())

	// Assert
	if merged.ID != venueID || strings.Join(merged.Aliases, ",") != aggID {
		t.Errorf("merged: id %s aliases %v", merged.ID, merged.Aliases)
	}
	if dropped.ID != aggID || strings.Join(dropped.Aliases, ",") != venueID {
		t.Errorf("winner dropped: id %s aliases %v, want %s [%s]", dropped.ID, dropped.Aliases, aggID, venueID)
	}
	if back.ID != venueID || strings.Join(back.Aliases, ",") != aggID {
		t.Errorf("winner back: id %s aliases %v", back.ID, back.Aliases)
	}
}

func TestKeepPreviousIDs(t *testing.T) {
	const d, other = "2026-12-20", "2026-12-21"
	for _, tc := range []struct {
		name string
		prev []model.Event
		cur  []model.Event
		want map[string]string // id -> aliases joined
	}{
		{
			name: "no previous run",
			cur:  []model.Event{{ID: "l", Date: d}},
			want: map[string]string{"l": ""},
		},
		{
			name: "former main id becomes an alias",
			prev: []model.Event{{ID: "w", Aliases: []string{"l"}, Date: d}},
			cur:  []model.Event{{ID: "l", Date: d}},
			want: map[string]string{"l": "w"},
		},
		{
			name: "aliases of the previous run stay",
			prev: []model.Event{{ID: "l", Aliases: []string{"w", "z"}, Date: d}},
			cur:  []model.Event{{ID: "l", Date: d}},
			want: map[string]string{"l": "w,z"},
		},
		{
			name: "matched through an alias of this run",
			prev: []model.Event{{ID: "x", Aliases: []string{"y"}, Date: d}},
			cur:  []model.Event{{ID: "w", Aliases: []string{"y"}, Date: d}},
			want: map[string]string{"w": "x,y"},
		},
		{
			name: "other date is another event",
			prev: []model.Event{{ID: "w", Aliases: []string{"l"}, Date: other}},
			cur:  []model.Event{{ID: "l", Date: d}},
			want: map[string]string{"l": ""},
		},
		{
			name: "split events keep their own ids",
			prev: []model.Event{{ID: "w", Aliases: []string{"l"}, Date: d}},
			cur:  []model.Event{{ID: "w", Date: d}, {ID: "l", Date: d}},
			want: map[string]string{"w": "", "l": ""},
		},
		{
			name: "unrelated event untouched",
			prev: []model.Event{{ID: "w", Aliases: []string{"l"}, Date: d}},
			cur:  []model.Event{{ID: "q", Date: d}},
			want: map[string]string{"q": ""},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Act
			keepPreviousIDs(tc.cur, tc.prev)
			cleanAliases(tc.cur)

			// Assert
			for _, e := range tc.cur {
				if got := strings.Join(e.Aliases, ","); got != tc.want[e.ID] {
					t.Errorf("%s: aliases %q, want %q", e.ID, got, tc.want[e.ID])
				}
			}
		})
	}
}
