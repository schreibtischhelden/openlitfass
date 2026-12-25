package app

import (
	"testing"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/model"
)

func TestSetLanguagesPrefersTheEventThenTheSourceThenTheContent(t *testing.T) {
	// Arrange
	events := []model.Event{{Language: "fr", SourceName: "club"}, {SourceName: "club"}, {SourceName: "inbox"}}
	languages := sourceLanguages([]config.Source{{Name: "club", Language: "en"}, {Name: "hof"}})

	// Act
	setLanguages(events, func(e model.Event) string { return e.SourceName }, languages, "de")

	// Assert
	for i, want := range []string{"fr", "en", "de"} {
		if events[i].Language != want {
			t.Errorf("event %d: %q, want %q", i, events[i].Language, want)
		}
	}
}
