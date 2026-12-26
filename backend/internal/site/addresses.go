package site

// Addresses of the pages per interface language. The default language has
// no prefix; every further one has the directory
// <language>/ in the output root. The words in the path come from the
// catalogue of the language (backend.path.*), so this file is the one place
// that knows the addresses: build-site, the templates, the sitemap and serve
// take them from here, and the pages hand them to the scripts.

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"openlitfass/backend/internal/i18n"
	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/langtag"
)

// StaticDir and PlacesDir are the directories of the static event and place
// pages before the path followed the language. Sites whose language uses other
// words keep redirects from them, and a web directory without the words in its
// catalogues falls back to them.
const (
	StaticDir = "termine"
	PlacesDir = "orte"
)

// Dirs are the directories of the static pages of one language.
type Dirs struct{ Events, Places string }

var pathWord = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// reservedWords are directories of the site that a path word must not take.
var reservedWords = []string{"css", "data", "js", "locales", FeedsDir, formerFeedsDir}

func dirsOf(texts *i18n.Catalogue) (Dirs, error) {
	word := func(key, fallback string) (string, error) {
		v := texts.T(key)
		if v == key {
			return fallback, nil
		}
		if !pathWord.MatchString(v) || slices.Contains(reservedWords, v) || slices.Contains(instance.InterfaceLanguages(), v) {
			return "", fmt.Errorf("%s: %q cannot be a directory of the site", key, v)
		}
		return v, nil
	}
	events, err := word("backend.path.events", StaticDir)
	if err != nil {
		return Dirs{}, err
	}
	places, err := word("backend.path.places", PlacesDir)
	if err != nil {
		return Dirs{}, err
	}
	if events == places {
		return Dirs{}, fmt.Errorf("backend.path: events and places are both %q", events)
	}
	return Dirs{Events: events, Places: places}, nil
}

// siteLanguage is one language the site is built in.
type siteLanguage struct {
	Code   string // primary subtag, for the default language that of instance.json
	Tag    string // the tag the pages are built with
	Prefix string // "" for the default language, else "<code>/"
	Name   string // its own name, for the list of versions
	Dirs   Dirs
	texts  *i18n.Catalogue
}

// siteLanguages returns the languages of a site, the default one first.
// language is a tag such as "de-AT", further are primary subtags.
func siteLanguages(webDir, language string, further []string) ([]siteLanguage, error) {
	load := func(code, tag, prefix string) (siteLanguage, error) {
		texts, err := i18n.Load(webDir, tag)
		if err != nil {
			return siteLanguage{}, err
		}
		dirs, err := dirsOf(texts)
		if err != nil {
			return siteLanguage{}, err
		}
		return siteLanguage{Code: code, Tag: tag, Prefix: prefix, Name: texts.T("backend.languageName"), Dirs: dirs, texts: texts}, nil
	}
	code, _, _ := strings.Cut(strings.ToLower(language), "-")
	def, err := load(code, language, "")
	if err != nil {
		return nil, err
	}
	all := []siteLanguage{def}
	for _, l := range further {
		next, err := load(l, l, l+"/")
		if err != nil {
			return nil, err
		}
		all = append(all, next)
	}
	return all, nil
}

// Rewrite maps addresses below From to the same ones below To. Both are
// directories relative to the site root, "" being the root.
type Rewrite struct{ From, To string }

// Rewrites are the addresses of a site that lead to another one: the prefixed
// form of the default language to the unprefixed one, and the directories from
// before the path followed the language to the present ones.
func Rewrites(webDir, language string, further []string) ([]Rewrite, error) {
	if language == "" {
		language = instance.DefaultLanguage
	}
	langs, err := siteLanguages(webDir, language, further)
	if err != nil {
		return nil, err
	}
	return rewritesOf(langs), nil
}

func rewritesOf(langs []siteLanguage) []Rewrite {
	def := langs[0]
	var r []Rewrite
	if len(langs) > 1 {
		r = append(r, Rewrite{From: def.Code + "/"})
	}
	if def.Dirs.Events != StaticDir {
		r = append(r, Rewrite{From: StaticDir + "/", To: def.Dirs.Events + "/"})
	}
	if def.Dirs.Places != PlacesDir {
		r = append(r, Rewrite{From: PlacesDir + "/", To: def.Dirs.Places + "/"})
	}
	return r
}

// version is the same page in another language.
type version struct{ Lang, Name, URL string }

// pageLinks is what a page knows about its address and its other versions.
type pageLinks struct {
	Assets string // relative path from the page to the site root, with the shared files
	// Menu is every version, the page itself included, for the language menu
	// of the header; nil on a site with one language.
	Menu []menuEntry
	// Alternates are the absolute addresses of all versions for hreflang,
	// OGLocales the og:locale of the other languages; both nil on a site with
	// one language, Alternates also without a baseUrl.
	Alternates []alternate
	OGLocales  []string
	// ContentLang is the language of the instance's content when the page has
	// another interface language, "" else.
	ContentLang string
	// Translations is the language whose data/translations.<language>.json the
	// app loads, "" without one.
	Translations string
	// Detect and DetectLanguage go to js/language.js, which only the pages
	// of the default language load: "en=../en/events/ fr=../fr/…", "" else.
	Detect         string
	DetectLanguage string
	// Map is what the maps of the page show and where their tiles are.
	Map mapView
	// Bundled: the page loads the bundles instead of the modules (bundle.go).
	Bundled bool
}

// menuEntry is one language in the menu of the header.
type menuEntry struct {
	version
	Current bool // the language of the page itself
}

// alternate is one hreflang entry of a page.
type alternate struct{ Lang, URL string }

// xDefault is the hreflang of the version for visitors of no listed language.
const xDefault = "x-default"

// alternatesOf returns every language version of a page, the page itself
// included, in the order of langs, then x-default for the default language.
// Addresses must be absolute, so nil without siteURL; also nil with only one
// language. sub is as in linksOf.
func alternatesOf(langs []siteLanguage, siteURL string, sub func(Dirs) string) []alternate {
	if siteURL == "" || len(langs) < 2 {
		return nil
	}
	url := func(l siteLanguage) string { return siteURL + "/" + l.Prefix + sub(l.Dirs) }
	all := make([]alternate, 0, len(langs)+1)
	for _, l := range langs {
		all = append(all, alternate{Lang: l.Code, URL: url(l)})
	}
	return append(all, alternate{Lang: xDefault, URL: url(langs[0])})
}

// links returns what the page of the language of b at sub knows about itself.
func (b *builder) links(sub func(Dirs) string) pageLinks {
	l := linksOf(b.langs, b.lang, sub)
	l.Alternates = alternatesOf(b.langs, b.siteURL(), sub)
	for _, other := range b.langs {
		const key = "backend.ogLocale"
		if v := other.texts.T(key); other.Code != b.lang.Code && v != key {
			l.OGLocales = append(l.OGLocales, v)
		}
	}
	l.ContentLang = b.contentLanguage()
	l.Map = mapViewOf(b.inst.Config, l.Assets)
	l.Translations = b.translationsFor()
	l.Bundled = b.bundled
	return l
}

// contentLanguage is the language of the content on the pages of another
// language, "" on those in the same one.
func (b *builder) contentLanguage() string {
	if langtag.Same(b.content, b.lang.Tag) {
		return ""
	}
	return b.content
}

// linksOf returns the links of a page of cur. sub is the path of the page
// within its language, for its words.
func linksOf(langs []siteLanguage, cur siteLanguage, sub func(Dirs) string) pageLinks {
	l := pageLinks{Assets: strings.Repeat("../", strings.Count(cur.Prefix+sub(cur.Dirs), "/"))}
	var detect []string
	for _, other := range langs {
		url := l.Assets + other.Prefix + sub(other.Dirs)
		if url == "" {
			url = "./"
		}
		current := other.Code == cur.Code
		if len(langs) > 1 {
			l.Menu = append(l.Menu, menuEntry{version: version{Lang: other.Code, Name: other.Name, URL: url}, Current: current})
		}
		if !current {
			detect = append(detect, other.Code+"="+url)
		}
	}
	if cur.Prefix == "" && len(detect) > 0 {
		l.Detect, l.DetectLanguage = strings.Join(detect, " "), cur.Code
	}
	return l
}
