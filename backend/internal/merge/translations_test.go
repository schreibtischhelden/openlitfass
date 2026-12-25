package merge

import (
	"testing"

	"openlitfass/backend/internal/model"
)

func TestMergeTakesTranslationsOver(t *testing.T) {
	t.Parallel()
	const d = "2027-01-10"
	english := func(t model.Translation) map[string]model.Translation {
		return map[string]model.Translation{"en": t}
	}
	for name, tt := range map[string]struct {
		winner, other func(*model.Event)
		want          model.Translation
	}{
		"the winner has none": {
			func(e *model.Event) { e.URL = "https://venue.example/1" },
			func(e *model.Event) {
				e.URL, e.Translations = "https://city.example/1", english(model.Translation{Title: "Reading", URL: "https://city.example/en/1"})
			},
			model.Translation{Title: "Reading"},
		},
		"the winner keeps its own": {
			func(e *model.Event) {
				e.Description, e.Translations = "Text", english(model.Translation{Title: "Reading"})
			},
			func(e *model.Event) {
				e.Description, e.Translations = "Anderer Text", english(model.Translation{Title: "Lecture", Description: "Other text"})
			},
			model.Translation{Title: "Reading"},
		},
		"with the description the winner lacks": {
			func(e *model.Event) { e.Translations = english(model.Translation{Title: "Reading"}) },
			func(e *model.Event) {
				e.Description, e.Translations = "Text", english(model.Translation{Title: "Lecture", Description: "Text in English"})
			},
			model.Translation{Title: "Reading", Description: "Text in English"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			winner, other := ev("venue", "Lesung", d, "20:00"), ev("city", "Lesung", d, "20:00")
			tt.winner(&winner)
			tt.other(&other)

			out := AcrossSources([]model.Event{other, winner}, map[string]int{"venue": 1})

			if len(out) != 1 || out[0].Translations["en"] != tt.want {
				t.Errorf("merged to %+v, want the translation %+v", out, tt.want)
			}
		})
	}
}
