package writer

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"openlitfass/backend/internal/atomicfile"
	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/model"
)

// TranslationsOutput is the top-level shape of data/translations.<language>.json:
// the texts of the events in a further language, by event id. It has no time
// stamp, so that it only changes with its content.
type TranslationsOutput struct {
	Format   int                          `json:"format"`
	Language string                       `json:"language"`
	Events   map[string]model.Translation `json:"events"`
}

// TranslationsFile is the name of the file with the texts in a language, next
// to events.json.
func TranslationsFile(language string) string { return "translations." + language + ".json" }

// ReadTranslations reads the texts in a language from the file in dir. A
// missing file is not an error: there are none.
func ReadTranslations(dir, language string) (TranslationsOutput, error) {
	out := TranslationsOutput{Format: Format, Language: language, Events: map[string]model.Translation{}}
	data, err := os.ReadFile(filepath.Join(dir, TranslationsFile(language)))
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return out, fmt.Errorf("%s: %w", TranslationsFile(language), err)
	}
	return out, nil
}

// LoadTranslations adds the texts in the given languages to events, from the
// files in dir (see ReadTranslations).
func LoadTranslations(dir string, events []model.Event, languages []string) error {
	for _, lang := range languages {
		out, err := ReadTranslations(dir, lang)
		if err != nil {
			return err
		}
		for i := range events {
			if t, ok := out.Events[events[i].ID]; ok {
				setTranslation(&events[i], lang, t)
			}
		}
	}
	return nil
}

func setTranslation(e *model.Event, lang string, t model.Translation) {
	// A copy: events made from one another share the map.
	all := maps.Clone(e.Translations)
	if all == nil {
		all = map[string]model.Translation{}
	}
	all[lang] = t
	e.Translations = all
}

// keepTranslations gives the events of sources whose translation failed this
// run (failed: source -> languages) the one of the previous run, as long as
// the text it translates is still the same.
func keepTranslations(events, previous []model.Event, failed map[string][]string) {
	if len(failed) == 0 {
		return
	}
	before := make(map[string]*model.Event, len(previous))
	for i := range previous {
		before[previous[i].ID] = &previous[i]
	}
	for i := range events {
		e := &events[i]
		old := before[e.ID]
		if old == nil || old.Title != e.Title || old.Description != e.Description {
			continue
		}
		for _, source := range e.Sources {
			for _, lang := range failed[source] {
				t, had := old.Translations[lang]
				if _, has := e.Translations[lang]; had && !has {
					setTranslation(e, lang, t)
				}
			}
		}
	}
}

// WriteTranslations writes the texts of events in each of languages to dir. A
// language without any has no file, and files of languages the site no longer
// offers are removed.
func WriteTranslations(dir string, events []model.Event, languages []string) error {
	all := slices.Concat(instance.InterfaceLanguages(), languages)
	slices.Sort(all)
	for _, lang := range slices.Compact(all) {
		path := filepath.Join(dir, TranslationsFile(lang))
		out := TranslationsOutput{Format: Format, Language: lang}
		if slices.Contains(languages, lang) {
			out.Events = textsIn(lang, events)
		}
		if len(out.Events) == 0 {
			if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			continue
		}
		data, err := json.MarshalIndent(out, "", "  ")
		if err != nil {
			return fmt.Errorf("marshal %s: %w", TranslationsFile(lang), err)
		}
		if err := atomicfile.WriteFile(path, append(data, '\n'), 0o644); err != nil {
			return fmt.Errorf("write %s: %w", path, err)
		}
	}
	return nil
}

// textsIn returns the texts of the events that have any in the language, by
// event id.
func textsIn(lang string, events []model.Event) map[string]model.Translation {
	texts := map[string]model.Translation{}
	for _, e := range events {
		if t := e.Translations[lang]; t != (model.Translation{}) {
			texts[e.ID] = t
		}
	}
	return texts
}
