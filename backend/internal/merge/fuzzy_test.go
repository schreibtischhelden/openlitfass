package merge

import (
	"sort"
	"strings"
	"testing"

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
	return Fuzzy(AcrossSources(events, priority), priority)
}

func titlesOf(events []model.Event) []string {
	var out []string
	for _, e := range events {
		out = append(out, e.Title+" ["+strings.Join(e.Sources, ",")+"]")
	}
	sort.Strings(out)
	return out
}

//nolint:funlen // accepted: over the size or complexity limit, split when next changed
func TestFuzzyMerge(t *testing.T) {
	const theater = "Beispiel-Bühne, Musterstraße 5, 99999 Musterstadt"
	tests := []struct {
		name   string
		events []model.Event
		want   int // events after the merge
	}{
		// Examples from #64 (a town calendar, a theatre and a church calendar),
		// moved to the example town.
		{"suffix after colon", []model.Event{
			at("theater", "Hänsel und Gretel", "18:00", "Beispiel-Bühne", theater),
			at("kulturkalender", "Hänsel und Gretel: Kaisersaal-Spezial", "18:00", "Kaisersaal", ""),
		}, 1},
		{"suffix after colon, two-word title", []model.Event{
			at("theater", "Sweeney Todd", "19:30", "Beispiel-Bühne", theater),
			at("kulturkalender", "Sweeney Todd: Kaisersaal-Spezial", "19:30", "", ""),
		}, 1},
		{"one shared word in the same church", []model.Event{
			at("kirche", "Frühbarocke Kirchenmusik", "17:00", "Dom St. Nikolai", "Musterstraße 54, 99999 Musterstadt"),
			at("kulturkalender", "Konzert Kirchenmusik der Universität", "17:00", "Dom St. Nikolai Musterstadt", ""),
		}, 1},
		{"generic prefix and choir name", []model.Event{
			at("kirche", "Weihnachtskonzert des Kammerchors", "16:00", "Marienkirche", "99999 Musterstadt"),
			at("kulturkalender", "Konzert: Weihnachtskonzert", "16:00", "St. Marien", "Musterstraße 35, 99999 Musterstadt"),
		}, 1},
		{"reworded with genitive", []model.Event{
			at("venue", "Kiezchor: Weihnachtskonzert", "18:00", "", ""),
			at("aggregator", "Weihnachtskonzert des Kiezchors", "18:00", "", ""),
		}, 1},
		{"venue and two aggregators", []model.Event{
			at("theater", "Sweeney Todd", "19:30", "Beispiel-Bühne", theater),
			at("kulturkalender", "Sweeney Todd: Kaisersaal-Spezial", "19:30", "", ""),
			at("stadt", "Premiere: Sweeney Todd", "19:30", "", ""),
		}, 1},

		// Must stay apart.
		{"same source, two rooms", []model.Event{
			at("fz", "Yoga am Abend", "18:00", "Raum 1", "99999 Musterstadt"),
			at("fz", "Yoga am Abend für Anfänger", "18:00", "Raum 2", "99999 Musterstadt"),
		}, 2},
		{"conflicting postcodes", []model.Event{
			at("a", "Kiezcafé im Hof", "16:00", "", "Musterstraße 23, 99999 Musterstadt"),
			at("b", "Kiezcafé im Hof: Sommerfest", "16:00", "", "Musterstraße 1, 00000 Nachbarstadt"),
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
			at("a", "Tanztee", "15:00", "Beispiel-Kulturzentrum", "99999 Musterstadt"),
			at("b", "Lesung im Hof", "15:00", "Beispiel-Kulturzentrum", "99999 Musterstadt"),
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
			at("a", "Führung", "11:00", "Altstadt", "99999 Musterstadt"),
			at("b", "Führung Altstadt", "11:00", "Altstadt", "99999 Musterstadt"),
			at("b", "Führung Dom", "11:00", "Altstadt", "99999 Musterstadt"),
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
	venue := at("theater", "Sweeney Todd", "19:30", "Beispiel-Bühne", "")
	venue.URL = "https://buehne.test/sweeney"
	agg := at("kulturkalender", "Sweeney Todd: Kaisersaal-Spezial", "19:30", "", "99999 Musterstadt")
	agg.URL = "https://kulturzentrum.test/1"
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
	if m.Description != "Musical." || m.Location.Address != "99999 Musterstadt" {
		t.Errorf("gaps not filled: %+v", m)
	}
	if len(m.Aliases) != 1 || m.Aliases[0] != aggID {
		t.Errorf("aliases = %v, want [%s]", m.Aliases, aggID)
	}
}

func TestCleanAliases(t *testing.T) {
	// Arrange
	events := []model.Event{
		{ID: "a", Aliases: []string{"z", "b", "x", "x", "../boese", ""}},
		{ID: "b", Aliases: []string{"x", "y"}},
	}

	// Act
	CleanAliases(events)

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
	got := AcrossSources([]model.Event{agg, carried}, map[string]int{"theater": 1})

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
			KeepPreviousIDs(tc.cur, tc.prev)
			CleanAliases(tc.cur)

			// Assert
			for _, e := range tc.cur {
				if got := strings.Join(e.Aliases, ","); got != tc.want[e.ID] {
					t.Errorf("%s: aliases %q, want %q", e.ID, got, tc.want[e.ID])
				}
			}
		})
	}
}
