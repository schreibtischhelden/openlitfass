package site

import (
	"encoding/xml"
	"path/filepath"
	"strings"
	"testing"
)

// alternateTags are the <link> elements of a page with the address of each
// language version, x-default being the German one.
func alternateTags(german, english string) []string {
	const tag = `<link rel="alternate" hreflang="`
	return []string{
		tag + `de" href="` + german + `">`,
		tag + `en" href="` + english + `">`,
		tag + `x-default" href="` + german + `">`,
	}
}

func TestBuildNamesEveryLanguageVersionInTheHead(t *testing.T) {
	// Act
	out := buildLanguages(t, "de", "en")

	// Assert
	pages := map[string]string{ // German file -> English file
		"index.html":                 "en/index.html",
		"termine/index.html":         "en/events/index.html",
		"termine/2030-06/index.html": "en/events/2030-06/index.html",
		"termine/lesung-1.html":      "en/events/lesung-1.html",
		"orte/index.html":            "en/places/index.html",
		"orte/hof.html":              "en/places/hof.html",
	}
	for german, english := range pages {
		address := func(file string) string {
			return "https://musterstadt.test/" + strings.TrimSuffix(file, "index.html")
		}
		wants := alternateTags(address(german), address(english))
		requireContains(t, out, german, append(wants, `<meta property="og:locale:alternate" content="en_GB">`)...)
		requireContains(t, out, english, append(wants, `<meta property="og:locale:alternate" content="de_DE">`)...)
	}
}

func TestBuildWithOneLanguageHasNoAlternatesOrContentMarks(t *testing.T) {
	// Act
	out := buildLanguages(t, "de")

	// Assert
	for _, file := range []string{"index.html", "termine/lesung-1.html", "orte/hof.html", "embed.html", "sitemap.xml"} {
		body := readFile(t, filepath.Join(out, filepath.FromSlash(file)))
		for _, unwanted := range []string{"hreflang", "og:locale:alternate", "data-content-lang", "xhtml", ` lang="de">Lesung`} {
			if strings.Contains(body, unwanted) {
				t.Errorf("%s contains %q", file, unwanted)
			}
		}
	}
}

func TestBuildMarksContentOnPagesOfAnotherLanguage(t *testing.T) {
	// Act
	out := buildLanguages(t, "de", "en")

	// Assert
	requireContains(t, out, "en/index.html", `<span lang="de">Testkiez</span>`, `<h3 class="event-card__title" lang="de">Lesung</h3>`)
	requireContains(t, out, "en/events/index.html", `<h3 class="event-card__title" lang="de">Lesung</h3>`)
	requireContains(t, out, "en/events/lesung-1.html", `href="../places/hof.html" lang="de">Hof</a>`, `lang="de">Lesung</h1>`)
	requireContains(t, out, "en/events/lesung-0.html", `lang="de">Lesung</a>`)
	requireContains(t, out, "en/places/index.html", `lang="de">Kultur</h2>`, `lang="de">Hof</h3>`)
	requireContains(t, out, "en/places/hof.html", `lang="de">Hof</h1>`)
	requireContains(t, out, "en/embed.html", `lang="de">Lesung</h3>`)
	for _, file := range []string{"index.html", "termine/lesung-1.html", "orte/hof.html"} {
		if body := readFile(t, filepath.Join(out, filepath.FromSlash(file))); strings.Contains(body, `lang="de">Lesung`) || strings.Contains(body, "data-content-lang") {
			t.Errorf("%s marks content in its own language", file)
		}
	}
}

func TestBuildNamesTheContentLanguageInTheStructuredData(t *testing.T) {
	// Act
	out := buildLanguages(t, "de", "en")

	// Assert
	for _, file := range []string{"termine/lesung-1.html", "en/events/lesung-1.html"} {
		requireContains(t, out, file, `"inLanguage":"de"`)
	}
}

func TestSitemapListsEveryLanguageVersionWithItsAlternates(t *testing.T) {
	// Act
	out := buildLanguages(t, "de", "en")

	// Assert
	var set struct {
		URLs []struct {
			Loc   string `xml:"loc"`
			Links []struct {
				Lang string `xml:"hreflang,attr"`
				Href string `xml:"href,attr"`
			} `xml:"http://www.w3.org/1999/xhtml link"`
		} `xml:"url"`
	}
	if err := xml.Unmarshal([]byte(readFile(t, filepath.Join(out, "sitemap.xml"))), &set); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, u := range set.URLs {
		var links []string
		for _, l := range u.Links {
			links = append(links, l.Lang+"="+l.Href)
		}
		got[u.Loc] = strings.Join(links, " ")
	}
	const base = "https://musterstadt.test/"
	for german, english := range map[string]string{
		"": "en/", "termine/": "en/events/", "termine/2030-06/": "en/events/2030-06/", "termine/lesung-1.html": "en/events/lesung-1.html",
		"orte/": "en/places/", "orte/hof.html": "en/places/hof.html",
	} {
		want := "de=" + base + german + " en=" + base + english + " x-default=" + base + german
		for _, loc := range []string{base + german, base + english} {
			if got[loc] != want {
				t.Errorf("alternates of %s = %q, want %q", loc, got[loc], want)
			}
		}
	}
	if len(set.URLs) != 12 {
		t.Errorf("%d addresses in the sitemap, want 12", len(set.URLs))
	}
}
