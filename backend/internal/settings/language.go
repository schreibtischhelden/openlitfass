package settings

import (
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"

	"openlitfass/backend/internal/instance"
)

// Environment variables of the languages of the site.
const (
	EnvLanguage  = "OL_LANGUAGE"  // language of the content and default interface language; instance.json language
	EnvLanguages = "OL_LANGUAGES" // further interface languages, comma-separated; instance.json languages
)

// languageTag is the shape of the BCP 47 tags in use: a language of two or
// three letters, optionally followed by script, region or variants.
var languageTag = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{1,8})*$`)

func parseLanguage(s string) (string, error) {
	if s = strings.TrimSpace(s); !languageTag.MatchString(s) {
		return "", errors.New(`want a language tag such as "en", "de" or "de-AT"`)
	}
	return s, nil
}

// baseLanguage is the primary subtag of a language tag, in lower case.
func baseLanguage(tag string) string {
	base, _, _ := strings.Cut(tag, "-")
	return strings.ToLower(base)
}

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

// checkedLanguage runs parse over raw, the value of the setting name; nil and
// a record in r if it is invalid.
func checkedLanguage(r *resolver, name, raw string, parse func(string) (string, error)) *string {
	v, err := parse(raw)
	if err != nil {
		r.fail(name, raw, err)
		return nil
	}
	return &v
}

// resolveLanguages resolves the language of the site and the further
// interface languages into s.
func resolveLanguages(r *resolver, c instance.Config, f Flags, s *Settings) {
	var flag, file, flagList, fileList *string
	if f.Language != nil {
		flag = checkedLanguage(r, "-language", *f.Language, parseLanguage)
	}
	if c.Language != "" {
		file = checkedLanguage(r, "instance.json language", c.Language, parseLanguage)
	}
	if f.Languages != nil {
		flagList = checkedLanguage(r, "-languages", *f.Languages, parseInterfaceLanguages)
	}
	if c.Languages != nil {
		if v, err := interfaceLanguages(c.Languages); err != nil {
			r.fail("instance.json languages", strings.Join(c.Languages, ","), err)
		} else {
			fileList = &v
		}
	}
	s.Language = resolve(r, layers[string]{
		flagName: "language", flag: flag,
		env: EnvLanguage, parse: parseLanguage,
		key: "language", file: file,
		def: Setting[string]{Value: instance.DefaultLanguage, Source: "default"},
	})
	s.Languages = resolve(r, layers[string]{
		flagName: "languages", flag: flagList,
		env: EnvLanguages, parse: parseInterfaceLanguages,
		key: "languages", file: fileList,
		def: Setting[string]{Value: "", Source: "default"},
	})
	if base := baseLanguage(s.Language.Value); slices.Contains(s.languageList(), base) {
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

// LogUntranslated warns when there are no interface texts for the language of
// the site.
func (s Settings) LogUntranslated(l *slog.Logger) {
	if !slices.Contains(instance.InterfaceLanguages(), baseLanguage(s.Language.Value)) {
		l.Warn("no interface texts for this language, the interface is shown in another one",
			slog.String("language", s.Language.Value), slog.String("from", s.Language.Source))
	}
}
