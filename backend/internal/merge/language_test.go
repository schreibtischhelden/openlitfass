package merge

import (
	"testing"

	"openlitfass/backend/internal/model"
)

func inLanguage(source, lang, description string) model.Event {
	return model.Event{Title: "Jazz", Date: "2030-06-15", Language: lang, Description: description, Source: model.SourceRef{Name: source, SourceID: "1"}}
}

func mergeTwo(t *testing.T, a, b model.Event) model.Event {
	t.Helper()
	merged := AcrossSources([]model.Event{a, b}, map[string]int{"a": 1})
	if len(merged) != 1 {
		t.Fatalf("%d events, want 1", len(merged))
	}
	return merged[0]
}

func TestAcrossSourcesMarksADescriptionInAnotherLanguage(t *testing.T) {
	// Arrange: b brings the description and its translation into the language
	// of a, whose title needs none.
	b := inLanguage("b", "en", "In the yard.")
	b.Translations = map[string]model.Translation{"de": {Title: "Jazz!", Description: "Im Hof."}}

	// Act
	e := mergeTwo(t, inLanguage("a", "de", ""), b)

	// Assert
	if e.Language != "de" || e.Description != "In the yard." || e.DescriptionLanguage != "en" {
		t.Errorf("got %q, description %q in %q", e.Language, e.Description, e.DescriptionLanguage)
	}
	if got := e.Translations["de"]; got != (model.Translation{Description: "Im Hof."}) {
		t.Errorf("German texts: %+v", got)
	}
}

func TestAcrossSourcesTakesADescriptionInAnotherLanguageAsTranslation(t *testing.T) {
	e := mergeTwo(t, inLanguage("a", "de", "Im Hof."), inLanguage("b", "en-GB", "In the yard."))

	if e.Description != "Im Hof." || e.DescriptionLanguage != "" || e.Translations["en"].Description != "In the yard." {
		t.Errorf("got %+v", e)
	}
}

func TestAcrossSourcesKeepsItsOwnDescriptionInTheSameLanguage(t *testing.T) {
	b := inLanguage("b", "en", "In the yard.")
	b.Translations = map[string]model.Translation{"de": {Title: "Jazz!", Description: "Anders."}}

	e := mergeTwo(t, inLanguage("a", "de", "Im Hof."), b)

	if _, ok := e.Translations["de"]; ok || e.Description != "Im Hof." {
		t.Errorf("got %+v", e)
	}
}
