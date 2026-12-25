package site

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/places"
	"openlitfass/backend/internal/writer"
)

// Translations of the content. fetch writes the texts of the events in a
// further language to data/translations.<language>.json, places.json holds
// those of the places. The pages of a language show them; what has none stays
// in the language of the instance and is marked with it (contentFuncs).

// translatedFields names the fields that a page shows in its own language
// although the content of the instance is in another one.
type translatedFields []string

// Translated reports whether the field is in the language of the page.
func (f translatedFields) Translated(field string) bool { return slices.Contains(f, field) }

// publicTranslations is data/translations.<language>.json of the site: the
// file of fetch plus the places.
type publicTranslations struct {
	writer.TranslationsOutput
	Places map[string]places.Translation `json:"places,omitempty"`
}

// writeTranslations writes the texts of every further language of the site to
// data/, and removes the files copied there for languages it does not have.
func (b *builder) writeTranslations(pl *places.File) error {
	dir := filepath.Join(b.out, "data")
	for _, code := range instance.InterfaceLanguages() {
		path := filepath.Join(dir, writer.TranslationsFile(code))
		isOffered := slices.ContainsFunc(b.langs[1:], func(l siteLanguage) bool { return l.Code == code })
		if !isOffered {
			if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			continue
		}
		out := publicTranslations{Places: placeTranslations(pl, code)}
		var err error
		if out.TranslationsOutput, err = writer.ReadTranslations(dir, code); err != nil {
			return err
		}
		if len(out.Events) == 0 && len(out.Places) == 0 {
			continue
		}
		if err := writeJSON(path, out); err != nil {
			return fmt.Errorf("write %s: %w", writer.TranslationsFile(code), err)
		}
	}
	return nil
}

func placeTranslations(pl *places.File, lang string) map[string]places.Translation {
	if pl == nil {
		return nil
	}
	all := map[string]places.Translation{}
	for _, p := range pl.Places {
		if t, ok := p.Translations[lang]; ok {
			all[p.ID] = t
		}
	}
	return all
}

// translationsFor is the language whose translations the app loads on the pages
// of the language of b, "" when there are none.
func (b *builder) translationsFor() string {
	if b.lang.Prefix == "" || !fileExists(filepath.Join(b.out, "data", writer.TranslationsFile(b.lang.Code))) {
		return ""
	}
	return b.lang.Code
}

// translateEvent puts the texts of e in the language lang in place of its own
// and returns the fields that have one.
func translateEvent(e *model.Event, lang string) translatedFields {
	t := e.Translations[lang]
	var fields translatedFields
	replace := func(field string, own *string, text string) {
		if text != "" {
			*own = text
			fields = append(fields, field)
		}
	}
	replace("title", &e.Title, t.Title)
	replace("description", &e.Description, t.Description)
	replace("url", &e.URL, t.URL)
	return fields
}

// translatePlace is translateEvent for a place.
func translatePlace(p *places.Place, lang string) translatedFields {
	t := p.Translations[lang]
	var fields translatedFields
	replace := func(field string, own *string, text string) {
		if text != "" {
			*own = text
			fields = append(fields, field)
		}
	}
	replace("description", &p.Description, t.Description)
	replace("openingHours", &p.OpeningHours, t.OpeningHours)
	replace("season", &p.Season, t.Season)
	return fields
}

// inLanguage is the schema.org inLanguage of an event on a page of the
// language tag whose content is in content: one tag, or both when only some of
// the texts are translated.
func inLanguage(e *staticEvent, tag, content string) any {
	title, description := e.Translated("title"), e.Translated("description") || e.Description == ""
	switch {
	case title && description:
		return tag
	case title || e.Translated("description"):
		return []string{content, tag}
	}
	return content
}
