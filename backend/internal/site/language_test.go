package site

import (
	"path/filepath"
	"strings"
	"testing"

	"openlitfass/backend/internal/settings"
)

func TestBuildUsesTheResolvedLanguage(t *testing.T) {
	for name, tt := range map[string]struct {
		opts settings.SiteOptions
		dir  string
		page string
		data string
	}{
		"default": {
			settings.SiteOptions{},
			"events",
			`<html lang="en"`,
			`"language": "en"`,
		},
		"resolved": {
			settings.SiteOptions{Language: "de-AT", Languages: []string{"en"}},
			"events",
			`<html lang="de-AT"`,
			`"languages": [`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			// Arrange
			inst, webDir, out := embedInstance(t)
			inst.Config.Language = "" // as in an instance.json without it

			// Act
			err := Build(t.Context(), inst, webDir, out, tt.opts, fixedNow, nil)

			// Assert
			if err != nil {
				t.Fatal(err)
			}
			if got := readFile(t, filepath.Join(out, tt.dir, "index.html")); !strings.Contains(got, tt.page) {
				t.Errorf("index.html does not contain %s", tt.page)
			}
			if got := readFile(t, filepath.Join(out, "data", "site.json")); !strings.Contains(got, tt.data) {
				t.Errorf("data/site.json does not contain %s: %s", tt.data, got)
			}
		})
	}
}

func TestBuildOffersALanguageMenuOnlyWithSeveralLanguages(t *testing.T) {
	for name, tt := range map[string]struct {
		languages []string
		want      []string
	}{
		"one language": {nil, nil},
		"two languages": {[]string{"en"}, []string{
			`<details class="lang-menu" id="languageMenu">`,
			`hreflang="de" lang="de" aria-current="true">Deutsch</a>`,
			`href="../en/events/" hreflang="en" lang="en">English</a>`,
		}},
	} {
		t.Run(name, func(t *testing.T) {
			// Arrange
			inst, webDir, out := embedInstance(t)

			// Act
			err := Build(t.Context(), inst, webDir, out, settings.SiteOptions{Language: "de", Languages: tt.languages, StaticPages: true}, fixedNow, nil)

			// Assert
			if err != nil {
				t.Fatal(err)
			}
			start := readFile(t, filepath.Join(out, "events", "index.html"))
			for _, want := range tt.want {
				if !strings.Contains(start, want) {
					t.Errorf("index.html does not contain %s", want)
				}
			}
			event := readFile(t, filepath.Join(out, "events", "film-1.html"))
			if has := strings.Contains(event, `id="languageMenu"`); has != (tt.want != nil) {
				t.Errorf("language menu on a static page: %v", has)
			}
			if tt.want == nil && strings.Contains(start, "lang-menu") {
				t.Error("index.html has a language menu")
			}
		})
	}
}
