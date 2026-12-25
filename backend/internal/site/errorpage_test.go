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
		`class="btn" href="/"`, `href="/orte/"`, `href="/css/style.css"`, `href="/impressum.html"`, `href="/termine/"`,
		`href="/en/404.html" hreflang="en"`)
	requireContains(t, out, "en/404.html", `<html lang="en">`, "This page does not exist", "Show current events",
		`class="btn" href="/en/"`, `href="/css/style.css"`, `href="/en/events/"`, `href="/404.html" hreflang="de"`)
	for file, unwanted := range map[string][]string{
		"404.html":    {"canonical", "x-default", "js/language.js", `href="../`},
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
	requireContains(t, out, "404.html", `class="btn" href="/kiez/"`, `href="/kiez/css/style.css"`)
	if page := readFile(t, filepath.Join(out, "404.html")); strings.Contains(page, "/termine/") || strings.Contains(page, "error-language") {
		t.Error("the error page links to the static list or looks for languages, the site has neither")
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
