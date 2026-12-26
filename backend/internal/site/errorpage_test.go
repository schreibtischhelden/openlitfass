package site

import (
	"path/filepath"
	"strings"
	"testing"

	"openlitfass/backend/internal/settings"
)

func TestBuildWritesAnErrorPagePerLanguage(t *testing.T) {
	// Act
	out := buildLanguages(t, "de", "en")

	// Assert
	requireContains(t, out, "404.html", `<html lang="de">`, "Diese Seite gibt es nicht", "Aktuelle Termine ansehen",
		`<meta name="robots" content="noindex">`, `data-base="/" data-languages="en"`,
		`class="btn" href="/events/"`, `href="/places/"`, `href="/css/style.css"`, `href="/impressum.html"`, `href="/saved/"`,
		`href="/en/events/" hreflang="en"`)
	requireContains(t, out, "en/404.html", `<html lang="en">`, "This page does not exist", "Show current events",
		`class="btn" href="/en/events/"`, `href="/css/style.css"`, `href="/en/saved/"`, `href="/events/" hreflang="de"`)
	for file, unwanted := range map[string][]string{
		"404.html":    {"canonical", "x-default", "js/start.js", `href="../`},
		"en/404.html": {"canonical", "x-default", "error-language.js", `href="../`},
		"sitemap.xml": {"404.html"},
	} {
		body := plainNames(readFile(t, filepath.Join(out, filepath.FromSlash(file))))
		for _, s := range unwanted {
			if strings.Contains(body, s) {
				t.Errorf("%s contains %q", file, s)
			}
		}
	}
}

func TestBuildErrorPageOfASiteInADirectory(t *testing.T) {
	// Arrange: one language, no places, no static pages
	inst, webDir, out := embedInstance(t)
	inst.Config.BaseURL = "https://musterstadt.test/kiez/"

	// Act
	err := Build(t.Context(), inst, webDir, out, settings.SiteOptions{Language: "de"}, fixedNow, nil)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	requireContains(t, out, "404.html", `class="btn" href="/kiez/events/"`, `href="/kiez/css/style.css"`)
	if page := readFile(t, filepath.Join(out, "404.html")); strings.Contains(page, "error-language") {
		t.Error("the error page looks for languages, the site has one")
	}
	requireMissing(t, out, "js/error-language.js")
}

func TestBuildKeepsTheErrorPageOfTheInstance(t *testing.T) {
	// Arrange
	inst, webDir, out := embedInstance(t)
	writeFile(t, filepath.Join(inst.SiteDir(), ErrorFile), "own page")

	// Act
	err := Build(t.Context(), inst, webDir, out, settings.SiteOptions{Language: "de"}, fixedNow, nil)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(out, ErrorFile)); got != "own page" {
		t.Errorf("404.html = %q", got)
	}
}
