package writer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openlitfass/backend/internal/model"
)

func translated(id, title string, t model.Translation) model.Event {
	return model.Event{ID: id, Title: title, Date: "2099-01-05", Sources: []string{"venue"}, Translations: map[string]model.Translation{"en": t}}
}

func TestWriteTranslationsAndReadThemBack(t *testing.T) {
	t.Parallel()
	// Arrange
	dir := t.TempDir()
	events := []model.Event{translated("lesung", "Lesung", model.Translation{Title: "Reading"}), {ID: "tanz", Title: "Tanz"}}

	// Act
	err := WriteTranslations(dir, events, []string{"en"})

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	read := []model.Event{{ID: "lesung"}, {ID: "tanz"}}
	if err := LoadTranslations(dir, read, []string{"en", "de"}); err != nil {
		t.Fatal(err)
	}
	if read[0].Translations["en"].Title != "Reading" || read[1].Translations != nil {
		t.Errorf("read %+v", read)
	}
}

func TestWriteTranslationsRemovesFilesWithoutUse(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		events    []model.Event
		languages []string
	}{
		"language no longer offered": {[]model.Event{translated("lesung", "Lesung", model.Translation{Title: "Reading"})}, nil},
		"no texts left":              {[]model.Event{{ID: "lesung", Title: "Lesung"}}, []string{"en"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), TranslationsFile("en"))
			if err := os.WriteFile(path, []byte(`{}`), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := WriteTranslations(filepath.Dir(path), tt.events, tt.languages); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Errorf("file still there: %v", err)
			}
		})
	}
}

func TestKeepTranslationsOfAFailedLanguage(t *testing.T) {
	t.Parallel()
	reading := model.Translation{Title: "Reading"}
	for name, tt := range map[string]struct {
		previous model.Event
		failed   map[string][]string
		want     string
	}{
		"failed":              {translated("lesung", "Lesung", reading), map[string][]string{"venue": {"en"}}, "Reading"},
		"did not fail":        {translated("lesung", "Lesung", reading), map[string][]string{"other": {"en"}}, ""},
		"the text is another": {translated("lesung", "Lesung mit Musik", reading), map[string][]string{"venue": {"en"}}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			events := []model.Event{{ID: "lesung", Title: "Lesung", Sources: []string{"venue"}}}

			keepTranslations(events, []model.Event{tt.previous}, tt.failed)

			if got := events[0].Translations["en"].Title; got != tt.want {
				t.Errorf("title = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestWriteWithCleansTranslations(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "events.json")
	e := translated("", "Lesung", model.Translation{Title: "Read\x00ing", URL: "javascript:alert(1)"})
	e.Source = model.SourceRef{Name: "venue", SourceID: "1"}

	events, err := WriteWith(path, []model.Event{e}, Options{})

	if err != nil {
		t.Fatal(err)
	}
	if got := events[0].Translations["en"]; strings.Contains(got.Title, "\x00") || got.URL != "" {
		t.Errorf("translation = %+q", got)
	}
	if data, err := os.ReadFile(path); err != nil || strings.Contains(string(data), "ranslation") {
		t.Errorf("events.json has the translation too: %s, %v", data, err)
	}
}

func TestWriteWithLeavesOutTheLanguageOfTheContent(t *testing.T) {
	// Arrange
	path := filepath.Join(t.TempDir(), "events.json")
	var events []model.Event
	for _, lang := range []string{"de", "en", "not a tag"} {
		events = append(events, model.Event{Title: "Quiz " + lang, Date: "2030-06-15", Language: lang, Source: model.SourceRef{Name: "venue", SourceID: lang}})
	}

	// Act
	if _, err := WriteWith(path, events, Options{ContentLanguage: "de"}); err != nil {
		t.Fatal(err)
	}

	// Assert
	written, err := LoadPrevious(path)
	if err != nil || len(written) != 3 {
		t.Fatalf("got %+v, %v", written, err)
	}
	for _, e := range written {
		want := ""
		if e.Title == "Quiz en" {
			want = "en"
		}
		if e.Language != want {
			t.Errorf("%s: language %q, want %q", e.Title, e.Language, want)
		}
	}
}
