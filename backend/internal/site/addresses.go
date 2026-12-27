package site

// Addresses of the pages: a directory for each view of the app, with the same
// English names in every interface language. The default language is in the
// output root (weekend/), every further one in a directory of its own
// (de/weekend/). build-site, the templates, the sitemap and serve take the
// addresses from here.

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"openlitfass/backend/internal/i18n"
	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/langtag"
)

// formerEventsDir and formerPlacesDir are the directories of the static pages
// up to v0.16.0, in every language.
const (
	formerEventsDir = "termine"
	formerPlacesDir = "orte"
)

// eventsDir and placesDir are the views that share their directory with the
// static pages.
const (
	eventsDir = "events"
	placesDir = "places"
)

// views are the directories of the app in each language, as web/js/address.js
// knows them.
var views = []string{eventsDir, "weekend", "period", placesDir, "saved", "about", "settings"}

// siteLanguage is one language the site is built in.
type siteLanguage struct {
	Code   string // primary subtag, for the default language that of instance.json
	Tag    string // the tag the pages are built with
	Prefix string // "" for the default language, else "<code>/"
	Name   string // its own name, for the list of versions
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
		return siteLanguage{Code: code, Tag: tag, Prefix: prefix, Name: texts.T("backend.languageName"), texts: texts}, nil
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

// Rewrites are the addresses of a site that lead to another one: the former
// directories of the static pages in every language, and the default language
// with its code in front to the one without. What the instance itself has at
// such an address (siteDir) stays.
func Rewrites(webDir, siteDir, language string, further []string) ([]Rewrite, error) {
	if language == "" {
		language = instance.DefaultLanguage
	}
	langs, err := siteLanguages(webDir, language, further)
	if err != nil {
		return nil, err
	}
	return rewritesOf(langs, siteDir), nil
}

func rewritesOf(langs []siteLanguage, siteDir string) []Rewrite {
	var r []Rewrite
	add := func(from, to string) {
		if !fileExists(filepath.Join(siteDir, filepath.FromSlash(from))) {
			r = append(r, Rewrite{From: from, To: to})
		}
	}
	addFormer := func(prefix string, l siteLanguage) {
		add(prefix+formerEventsDir+"/", l.Prefix+eventsDir+"/")
		add(prefix+formerPlacesDir+"/", l.Prefix+placesDir+"/")
	}
	for _, l := range langs {
		addFormer(l.Prefix, l)
	}
	if len(langs) > 1 {
		// The more specific ones first: the first match counts.
		addFormer(langs[0].Code+"/", langs[0])
		add(langs[0].Code+"/", "")
	}
	return r
}

// version is the same page in another language.
type version struct{ Lang, Name, URL string }

// pageLinks is what a page knows about its address and its other versions.
type pageLinks struct {
	Assets string // relative path from the page to the site root, with the shared files
	Root   string // relative path from the page to the directory of its language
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
	// FeedsPrefix is "<code>/" on the pages of a further language, which has
	// calendar feeds of its own, "" else and without feeds.
	FeedsPrefix string
	// Detect and DetectLanguage go to js/language.js, which only the pages of
	// the default language load: "en=../en/events/ fr=../fr/…", "" else.
	Detect         string
	DetectLanguage string
	// Map is what the maps of the page show and where their tiles are.
	Map mapView
	// Bundled: the page loads the bundles instead of the modules (bundle.go).
	Bundled bool
}

// View is the address of a view of the app in the language of the page.
func (l pageLinks) View(name string) (string, error) {
	if !slices.Contains(views, name) {
		return "", fmt.Errorf("unknown view %q", name)
	}
	return l.Root + name + "/", nil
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
// language. path is that of the page within its language.
func alternatesOf(langs []siteLanguage, siteURL, path string) []alternate {
	if siteURL == "" || len(langs) < 2 {
		return nil
	}
	url := func(l siteLanguage) string { return siteURL + "/" + l.Prefix + path }
	all := make([]alternate, 0, len(langs)+1)
	for _, l := range langs {
		all = append(all, alternate{Lang: l.Code, URL: url(l)})
	}
	return append(all, alternate{Lang: xDefault, URL: url(langs[0])})
}

// links returns what the page of the language of b at path knows about itself.
func (b *builder) links(path string) pageLinks {
	l := linksOf(b.langs, b.lang, path)
	l.Alternates = alternatesOf(b.langs, b.siteURL(), path)
	for _, other := range b.langs {
		const key = "backend.ogLocale"
		if v := other.texts.T(key); other.Code != b.lang.Code && v != key {
			l.OGLocales = append(l.OGLocales, v)
		}
	}
	l.ContentLang = b.contentLanguage()
	l.Map = mapViewOf(b.inst.Config, b.darkTiles, l.Assets)
	l.Translations = b.translationsFor()
	l.FeedsPrefix = b.feedsPrefix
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

// linksOf returns the links of a page of cur. path is that of the page
// within its language.
func linksOf(langs []siteLanguage, cur siteLanguage, path string) pageLinks {
	l := pageLinks{
		Assets: strings.Repeat("../", strings.Count(cur.Prefix+path, "/")),
		Root:   strings.Repeat("../", strings.Count(path, "/")),
	}
	if len(langs) == 1 {
		return l
	}
	var detect []string
	for _, other := range langs {
		v := version{Lang: other.Code, Name: other.Name, URL: l.Assets + other.Prefix + path}
		l.Menu = append(l.Menu, menuEntry{version: v, Current: other.Code == cur.Code})
		if other.Code != cur.Code {
			detect = append(detect, other.Code+"="+v.URL)
		}
	}
	if cur.Prefix == "" {
		l.Detect, l.DetectLanguage = strings.Join(detect, " "), cur.Code
	}
	return l
}
