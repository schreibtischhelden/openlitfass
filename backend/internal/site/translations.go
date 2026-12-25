package site

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/langtag"
	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/places"
	"openlitfass/backend/internal/writer"
)

// Translations of the content. fetch writes the texts of the events in a
// further language to data/translations.<language>.json, places.json holds
// those of the places. The pages of a language show them; what has none stays
// in its own language and is marked with it (contentFuncs).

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
	events, err := writer.LoadPrevious(b.inst.EventsOutput())
	if err != nil {
		return fmt.Errorf("load events: %w", err)
	}
	codes := slices.Concat(instance.InterfaceLanguages(), []string{b.langs[0].Code})
	slices.Sort(codes)
	for _, code := range slices.Compact(codes) {
		path := filepath.Join(dir, writer.TranslationsFile(code))
		isOffered := slices.ContainsFunc(b.langs, func(l siteLanguage) bool { return l.Code == code })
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
		out.Events = b.otherTexts(events, code, out.Events)
		if len(out.Events) == 0 && len(out.Places) == 0 {
			continue
		}
		if err := writeJSON(path, out); err != nil {
			return fmt.Errorf("write %s: %w", writer.TranslationsFile(code), err)
		}
	}
	return nil
}

// otherTexts returns the texts of the events in the language lang without those
// for texts that are in it already (withoutOwn).
func (b *builder) otherTexts(events []model.Event, lang string, texts map[string]model.Translation) map[string]model.Translation {
	all := make(map[string]model.Translation, len(texts))
	for i := range events {
		if t := b.withoutOwn(&events[i], lang, texts[events[i].ID]); t != (model.Translation{}) {
			all[events[i].ID] = t
		}
	}
	return all
}

// withoutOwn empties the fields of t, the texts of e in the language lang,
// whose text in e is in that language itself.
func (b *builder) withoutOwn(e *model.Event, lang string, t model.Translation) model.Translation {
	if langtag.Same(cmp.Or(e.Language, b.content), lang) {
		t.Title, t.URL = "", ""
	}
	if langtag.Same(cmp.Or(e.LanguageOfDescription(), b.content), lang) {
		t.Description = ""
	}
	return t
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
	if !fileExists(filepath.Join(b.out, "data", writer.TranslationsFile(b.lang.Code))) {
		return ""
	}
	return b.lang.Code
}

// eventLanguages are the languages of the texts of an event on a page.
type eventLanguages struct {
	TitleLang, DescriptionLang string
	TextLang                   string // of everything else
}

// translateEvent puts the texts of e in the language of the page in place of its
// own and returns the languages of the result.
func (b *builder) translateEvent(e *model.Event) eventLanguages {
	own := cmp.Or(e.Language, b.content)
	langs := eventLanguages{TitleLang: own, DescriptionLang: cmp.Or(e.LanguageOfDescription(), b.content), TextLang: own}
	t := b.withoutOwn(e, b.lang.Code, e.Translations[b.lang.Code])
	if t.Title != "" {
		e.Title, langs.TitleLang = t.Title, b.lang.Tag
	}
	if t.Description != "" {
		e.Description, langs.DescriptionLang = t.Description, b.lang.Tag
	}
	if t.URL != "" {
		e.URL = t.URL
	}
	return langs
}

// translatePlace puts the texts of p in the language lang in place of its own
// and returns the fields that have one.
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

// inLanguage is the schema.org inLanguage of an event: one tag, or both when the
// title and the description are in different languages.
func inLanguage(e *staticEvent) any {
	if e.Description == "" || e.TitleLang == e.DescriptionLang {
		return e.TitleLang
	}
	return []string{e.TitleLang, e.DescriptionLang}
}
