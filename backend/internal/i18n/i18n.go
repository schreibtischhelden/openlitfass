// Package i18n reads the texts of the interface from the catalogues in
// <web>/locales/, one JSON file per language. The front end uses the same
// files (web/js/i18n.js), so a text exists once.
//
// A catalogue maps flat dotted keys to plain text with {name} placeholders;
// a text that depends on a number has the keys key.one and key.other. Keys
// that start with BackendPrefix are used by the Go code and the templates
// only.
package i18n

import (
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Base is the language every chain of fallbacks ends with. It has to be the
// same as BASE in web/js/i18n.js.
const Base = "en"

// Dir is the directory of the catalogues below the web directory.
const Dir = "locales"

// BackendPrefix starts the keys that the front end does not use; the pages
// do not carry them (Page).
const BackendPrefix = "backend."

// Catalogue holds the texts of one language, with those of its fallbacks
// where it has none itself. The zero value and nil have no texts.
type Catalogue struct {
	locale string
	texts  map[string]string
}

var validTag = regexp.MustCompile(`^[a-z]{2,8}(-[a-z0-9]{1,8})*$`)

// lookupChain returns the languages asked for a text, in this order: tag
// itself, what remains without its last parts, and Base. The first own of
// them come from tag. "en-x-pirate" gives "en-x-pirate", "en" and Base.
func lookupChain(tag string) (chain []string, own int) {
	tag = strings.ToLower(tag)
	if validTag.MatchString(tag) {
		for tag != "" {
			chain = append(chain, tag)
			tag = parent(tag)
		}
	}
	own = len(chain)
	if own == 0 || chain[own-1] != Base {
		chain = append(chain, Base)
	}
	return chain, own
}

// parent cuts the last part of tag, and a single character before it, which
// means nothing on its own ("en-x").
func parent(tag string) string {
	i := strings.LastIndexByte(tag, '-')
	if i < 0 {
		return ""
	}
	tag = tag[:i]
	if i = len(tag) - 2; i > 0 && tag[i] == '-' {
		tag = tag[:i]
	}
	return tag
}

// Load reads the catalogue of a language (a tag such as "de-AT") from the web
// directory, with its fallbacks. Only the file of Base has to exist. A
// language without a file of its own gives the catalogue of Base.
func Load(webDir, language string) (*Catalogue, error) {
	chain, own := lookupChain(language)
	c := &Catalogue{locale: Base, texts: map[string]string{}}
	for i := len(chain) - 1; i >= 0; i-- {
		texts, err := read(filepath.Join(webDir, Dir, chain[i]+".json"))
		if errors.Is(err, fs.ErrNotExist) && chain[i] != Base {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("texts of the interface: %w", err)
		}
		maps.Copy(c.texts, texts)
		if i < own {
			c.locale = language
		}
	}
	return c, nil
}

func read(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var texts map[string]string
	if err := json.Unmarshal(data, &texts); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return texts, nil
}

// Locale is the language tag that formats (dates, numbers, plurals) follow:
// the one passed to Load, or Base when all texts come from there, so that
// dates and texts are in the same language.
func (c *Catalogue) Locale() string {
	if c == nil || c.locale == "" {
		return Base
	}
	return c.locale
}

// T returns the text of key. params are names of placeholders, each followed
// by its value; a placeholder without a value stays as it is. A key without a
// text is returned itself. The result is plain text, not HTML.
func (c *Catalogue) T(key string, params ...any) string {
	text, ok := c.lookup(key)
	if !ok {
		return key
	}
	return fill(text, params)
}

// N is T for a text that depends on the number count, which also fills the
// placeholder {count}.
func (c *Catalogue) N(key string, count int, params ...any) string {
	text, ok := c.lookup(key + "." + pluralForm(count))
	if !ok {
		text, ok = c.lookup(key + ".other")
	}
	if !ok {
		return key
	}
	return fill(text, append([]any{"count", count}, params...))
}

func (c *Catalogue) lookup(key string) (string, bool) {
	if c == nil {
		return "", false
	}
	text, ok := c.texts[key]
	return text, ok
}

// fill replaces all placeholders in one pass, so that a value containing
// {name} stays as it is.
func fill(text string, params []any) string {
	if len(params) < 2 {
		return text
	}
	pairs := make([]string, 0, len(params))
	for i := 0; i+1 < len(params); i += 2 {
		pairs = append(pairs, fmt.Sprintf("{%v}", params[i]), fmt.Sprint(params[i+1]))
	}
	return strings.NewReplacer(pairs...).Replace(text)
}

// pluralForm is the plural category of a whole number, as Intl.PluralRules
// names it. English and German have the same rule; a language with another one
// needs its case here.
func pluralForm(count int) string {
	if count == 1 {
		return "one"
	}
	return "other"
}

// Page returns the texts a page needs for its scripts: those whose key starts
// with one of prefixes, or without any all of the front end.
func (c *Catalogue) Page(prefixes ...string) map[string]string {
	texts := map[string]string{}
	if c == nil {
		return texts
	}
	for key, text := range c.texts {
		if !strings.HasPrefix(key, BackendPrefix) && (len(prefixes) == 0 || hasAnyPrefix(key, prefixes)) {
			texts[key] = text
		}
	}
	return texts
}

func hasAnyPrefix(key string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(key, p) {
			return true
		}
	}
	return false
}

// Funcs are the template functions for the texts:
//
//	{{t "event.source"}}                        T
//	{{t "time.at" "start" .StartTime}}          T with a placeholder
//	{{n "backend.eventCount" .Count}}           N
//	{{texts "map." "share."}}, {{textsLocale}}  Page and Locale, for i18n.js
func (c *Catalogue) Funcs() template.FuncMap {
	return template.FuncMap{"t": c.T, "n": c.N, "texts": c.Page, "textsLocale": c.Locale}
}
