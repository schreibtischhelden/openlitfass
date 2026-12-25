package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"

	"openlitfass/backend/internal/langtag"
	"openlitfass/backend/internal/mapping"
)

// Translation says how a source is read in a further language: every field
// set here replaces that of the source, the others stay ("extract" and
// "mapping" entry by entry). A page in another language usually has another
// address and writes dates and times differently.
type Translation struct {
	URL string `json:"url,omitempty"`
	// Params are parameters of the source's preset, e.g. its language.
	Params          map[string]string      `json:"params,omitempty"`
	Steps           []Step                 `json:"steps,omitempty"`
	ItemsPath       string                 `json:"itemsPath,omitempty"`
	ItemSelector    string                 `json:"itemSelector,omitempty"`
	SectionSelector string                 `json:"sectionSelector,omitempty"`
	Extract         map[string]ExtractRule `json:"extract,omitempty"`
	Mapping         *mapping.Rules         `json:"mapping,omitempty"`
}

// translationLanguage is the shape of the languages of an instance
// (instance.InterfaceLanguages).
var translationLanguage = regexp.MustCompile(`^[a-z]{2,3}$`)

// checkLanguage checks "language", which must not be among the translations.
func (c *Source) checkLanguage() error {
	if c.Language == "" {
		return nil
	}
	tag, err := langtag.Parse(c.Language)
	if err != nil {
		return fmt.Errorf("language: %w, got %q", err, c.Language)
	}
	c.Language = tag
	if _, ok := c.Translations[langtag.Base(tag)]; ok {
		return fmt.Errorf("translations.%s: %q is already the language of the source", langtag.Base(tag), tag)
	}
	return nil
}

// resolveTranslations sets c.Translated from the "translations" of data, the
// source file c was decoded from. base returns the config of the source's
// preset with the given parameters, nil without a preset.
func (c *Source) resolveTranslations(data []byte, base func(params map[string]string) ([]byte, error)) error {
	if len(c.Translations) == 0 {
		return nil
	}
	if c.Type == "openlitfass" {
		return errors.New(`translations: not supported for the type "openlitfass"`)
	}
	var file struct {
		Translations map[string]json.RawMessage `json:"translations"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return fmt.Errorf("translations: %w", err)
	}
	c.Translated = make(map[string]Source, len(c.Translations))
	for _, lang := range slices.Sorted(maps.Keys(c.Translations)) {
		if !translationLanguage.MatchString(lang) {
			return fmt.Errorf(`translations: want a language such as "en", got %q`, lang)
		}
		s, err := c.translated(c.Translations[lang], data, file.Translations[lang], base)
		if err != nil {
			return fmt.Errorf("translations.%s: %w", lang, err)
		}
		c.Translated[lang] = s
	}
	return nil
}

// translated is the source of data with the fields of raw, the JSON of tr, on
// top. It decodes everything anew, so that it shares nothing with c.
func (c *Source) translated(tr Translation, data, raw []byte, base func(params map[string]string) ([]byte, error)) (Source, error) {
	var s Source
	params := maps.Clone(c.Params)
	if len(tr.Params) > 0 {
		if params == nil {
			params = map[string]string{}
		}
		maps.Copy(params, tr.Params)
	}
	preset, err := base(params)
	if err != nil {
		return s, err
	}
	if preset == nil && len(tr.Params) > 0 {
		return s, errors.New(`"params" without a "preset"`)
	}
	if preset != nil {
		if err := json.Unmarshal(preset, &s); err != nil {
			return s, err
		}
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return s, err
	}
	if tr.Steps != nil {
		// Decoding into a filled list would mix old and new entries.
		s.Steps = nil
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		return s, err
	}
	s.Params, s.Translations, s.Status = params, nil, nil
	return s, ValidateAuthEnv(s.AuthEnv, s.URL)
}
