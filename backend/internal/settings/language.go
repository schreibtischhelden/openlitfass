package settings

import (
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/langtag"
)

// Environment variables of the languages of the site.
const (
	EnvLanguage        = "OL_LANGUAGE"         // default interface language; instance.json language
	EnvLanguages       = "OL_LANGUAGES"        // further interface languages, comma-separated; instance.json languages
	EnvContentLanguage = "OL_CONTENT_LANGUAGE" // language of the content; instance.json contentLanguage
)

// interfaceLanguages checks a list of further interface languages and joins
// them with commas, in lower case and in the given order. Only languages with
// a catalogue are accepted, each once.
func interfaceLanguages(list []string) (string, error) {
	shipped := instance.InterfaceLanguages()
	out := make([]string, 0, len(list))
	for _, l := range list {
		v := strings.ToLower(strings.TrimSpace(l))
		if !slices.Contains(shipped, v) {
			return "", fmt.Errorf("unknown interface language %q, want one of %s", l, strings.Join(shipped, ", "))
		}
		if slices.Contains(out, v) {
			return "", fmt.Errorf("%q is listed twice", v)
		}
		out = append(out, v)
	}
	return strings.Join(out, ","), nil
}

// parseInterfaceLanguages is interfaceLanguages for a comma-separated list;
// a blank one is empty.
func parseInterfaceLanguages(s string) (string, error) {
	if strings.TrimSpace(s) == "" {
		return "", nil
	}
	return interfaceLanguages(strings.Split(s, ","))
}

// checkedText runs parse over raw, the value of the setting name; nil and
// a record in r if it is invalid.
func checkedText(r *resolver, name, raw string, parse func(string) (string, error)) *string {
	v, err := parse(raw)
	if err != nil {
		r.fail(name, raw, err)
		return nil
	}
	return &v
}

// resolveLanguages resolves the language of the site, the further interface
// languages and the language of the content into s.
func resolveLanguages(r *resolver, c instance.Config, f Flags, s *Settings) {
	var flag, file, flagList, fileList, flagContent, fileContent *string
	if f.Language != nil {
		flag = checkedText(r, "-language", *f.Language, langtag.Parse)
	}
	if c.Language != "" {
		file = checkedText(r, "instance.json language", c.Language, langtag.Parse)
	}
	if f.Languages != nil {
		flagList = checkedText(r, "-languages", *f.Languages, parseInterfaceLanguages)
	}
	if c.Languages != nil {
		if v, err := interfaceLanguages(c.Languages); err != nil {
			r.fail("instance.json languages", strings.Join(c.Languages, ","), err)
		} else {
			fileList = &v
		}
	}
	if f.ContentLanguage != nil {
		flagContent = checkedText(r, "-content-language", *f.ContentLanguage, langtag.Parse)
	}
	if c.ContentLanguage != "" {
		fileContent = checkedText(r, "instance.json contentLanguage", c.ContentLanguage, langtag.Parse)
	}
	s.Language = resolve(r, layers[string]{
		flagName: "language", flag: flag,
		env: EnvLanguage, parse: langtag.Parse,
		key: "language", file: file,
		def: Setting[string]{Value: instance.DefaultLanguage, Source: "default"},
	})
	s.Languages = resolve(r, layers[string]{
		flagName: "languages", flag: flagList,
		env: EnvLanguages, parse: parseInterfaceLanguages,
		key: "languages", file: fileList,
		def: Setting[string]{Value: "", Source: "default"},
	})
	s.ContentLanguage = resolve(r, layers[string]{
		flagName: "content-language", flag: flagContent,
		env: EnvContentLanguage, parse: langtag.Parse,
		key: "contentLanguage", file: fileContent,
		def: Setting[string]{Value: s.Language.Value, Source: "language"},
	})
	if base := langtag.Base(s.Language.Value); slices.Contains(s.languageList(), base) {
		r.fail(s.Languages.Source, s.Languages.Value, fmt.Errorf("%q is already the language (%s)", base, s.Language.Source))
	}
}

// languageList is s.Languages as a list; nil when there are none.
func (s Settings) languageList() []string {
	if s.Languages.Value == "" {
		return nil
	}
	return strings.Split(s.Languages.Value, ",")
}

// siteLanguages are the interface languages of the site, the default first, as
// primary subtags.
func (s Settings) siteLanguages() []string {
	return append([]string{langtag.Base(s.Language.Value)}, s.languageList()...)
}

// LogUntranslated warns when there are no interface texts for the language of
// the site.
func (s Settings) LogUntranslated(l *slog.Logger) {
	if !slices.Contains(instance.InterfaceLanguages(), langtag.Base(s.Language.Value)) {
		l.Warn("no interface texts for this language, the interface is shown in another one",
			slog.String("language", s.Language.Value), slog.String("from", s.Language.Source))
	}
}
