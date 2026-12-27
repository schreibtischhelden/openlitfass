package site

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/settings"
)

var coreWeb = filepath.Join("..", "..", "..", "web")

// buildLanguages builds an instance with one upcoming event and one place in
// language, with further interface languages.
func buildLanguages(t *testing.T, language string, further ...string) string {
	t.Helper()
	now := time.Date(2030, 6, 14, 8, 0, 0, 0, time.UTC)
	instDir := t.TempDir()
	writeFile(t, filepath.Join(instDir, "instance.json"),
		`{"name":"Testkiez","baseUrl":"https://musterstadt.test","imprintUrl":"impressum.html"}`)
	writeFile(t, filepath.Join(instDir, "data", "events.json"), `{"events":[
	  {"id":"lesung-1","aliases":["lesung-0"],"title":"Lesung","date":"2030-06-15","location":{"name":"Hof"},"price":{"free":true,"amount":null}}]}`)
	writeFile(t, filepath.Join(instDir, "places.json"), `{"types":[{"name":"Kultur","icon":["M0 0"]}],
	  "places":[{"id":"hof","name":"Hof","type":"Kultur","hours":"Mo-Fr 10:00-18:00"}]}`)
	inst, err := instance.Load(instDir)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "out")
	opts := settings.SiteOptions{StaticPages: true, Sitemap: true, Embed: true, Language: language, Languages: further}
	if err := Build(t.Context(), inst, coreWeb, out, opts, func() time.Time { return now }, nil); err != nil {
		t.Fatal(err)
	}
	return out
}

func requireContains(t *testing.T, out, file string, wants ...string) {
	t.Helper()
	body := plainNames(readFile(t, filepath.Join(out, filepath.FromSlash(file))))
	for _, want := range wants {
		if !strings.Contains(body, want) {
			t.Errorf("%s lacks %q", file, want)
		}
	}
}

func requireMissing(t *testing.T, out string, files ...string) {
	t.Helper()
	for _, f := range files {
		if _, err := os.Stat(filepath.Join(out, filepath.FromSlash(f))); err == nil {
			t.Errorf("%s must not exist", f)
		}
	}
}

func TestBuildInOneLanguageHasNoLanguageDirectory(t *testing.T) {
	// Act
	out := buildLanguages(t, "de")

	// Assert
	requireContains(t, out, "index.html", `content="0; url=events/"`, `href="https://musterstadt.test/events/"`, "js/start.js")
	requireContains(t, out, "events/index.html", `<html lang="de" data-root="../">`, `href="lesung-1.html"`)
	requireContains(t, out, "events/lesung-1.html", `href="https://musterstadt.test/events/lesung-1.html"`)
	requireContains(t, out, "404.html", `href="/events/"`)
	requireLacks(t, out, "events/index.html", "js/language.js")
	requireMissing(t, out, "de", "en", "js/error-language.js", "js/language.js")
}

func TestBuildWritesFurtherLanguagesBelowTheirDirectory(t *testing.T) {
	// Act
	out := buildLanguages(t, "de", "en")

	// Assert
	requireContains(t, out, "events/index.html", `<html lang="de" data-root="../">`, `href="../css/style.css"`,
		`href="https://musterstadt.test/events/"`, `href="lesung-1.html"`, `href="2030-06/"`,
		`href="../en/events/" hreflang="en" lang="en">English</a>`)
	requireContains(t, out, "en/events/index.html", `<html lang="en" data-root="../../" data-content-lang="de" data-feeds="en/">`,
		`href="https://musterstadt.test/en/events/"`, `href="../../events/" hreflang="de" lang="de">Deutsch</a>`)
	requireContains(t, out, "en/events/lesung-1.html", `href="https://musterstadt.test/en/events/lesung-1.html"`,
		`href="../events/"`, `href="../../css/style.css"`, `href="../../impressum.html"`,
		`href="../../events/lesung-1.html" hreflang="de"`)
	requireContains(t, out, "en/places/hof.html", "Mon", `href="../events/lesung-1.html"`)
	requireContains(t, out, "en/embed.html", `href="../css/embed.css"`, `href="../en/feeds/all.ics"`)
	requireContains(t, out, "en/events/lesung-0.html", "url=lesung-1.html")
	requireContains(t, out, "data/places.json", `"hoursViews"`, "Mon")
	// Nothing is translated: the feeds of the language are there all the same,
	// with the original texts.
	requireContains(t, out, "en/feeds/all.ics", "SUMMARY:Lesung")
	requireContains(t, out, "en/feeds/place/hof.ics", "SUMMARY:Lesung")
	requireMissing(t, out, "en/data", "en/kalender")
}

func TestBuildWritesAPageForEveryView(t *testing.T) {
	// Act
	out := buildLanguages(t, "de", "en")

	// Assert
	for dir, title := range map[string]string{
		"events": "Testkiez", "weekend": "Wochenende – Testkiez", "period": "Zeitraum – Testkiez", "places": "Orte – Testkiez",
		"saved": "Gemerkt", "about": "Über", "settings": "Einstellungen – Testkiez",
		"en/events": "Testkiez", "en/weekend": "Weekend – Testkiez", "en/period": "Period – Testkiez", "en/places": "Places – Testkiez",
		"en/saved": "Saved", "en/about": "About", "en/settings": "Settings – Testkiez",
	} {
		requireContains(t, out, dir+"/index.html", "<title>"+title, `<link rel="canonical" href="https://musterstadt.test/`+dir+`/">`)
		hasNoIndex := strings.Contains(readFile(t, filepath.Join(out, filepath.FromSlash(dir), "index.html")), `content="noindex"`)
		isOnDevice := slices.Contains([]string{"saved", "settings"}, strings.TrimPrefix(dir, "en/"))
		if hasNoIndex != isOnDevice {
			t.Errorf("%s: noindex = %v", dir, hasNoIndex)
		}
	}
}

func TestBuildTellsTheServiceWorkerAndTheManifestsTheAddresses(t *testing.T) {
	// Act
	out := buildLanguages(t, "de", "en")

	// Assert
	requireContains(t, out, "sw.js", `"./"`, `"events/"`, `"manifest.webmanifest"`, `"en/"`, `"en/events/"`, `"en/manifest.webmanifest"`, `"js/start.js"`, `"js/language.js"`,
		`[["events/","weekend/","period/","places/","saved/","about/","settings/"],["en/events/",`)
	requireContains(t, out, "manifest.webmanifest", `"start_url": "./"`, `"scope": "./"`, `"src": "favicon.svg"`)
	requireContains(t, out, "en/manifest.webmanifest", `"start_url": "./"`, `"scope": "../"`, `"src": "../favicon.svg"`, `"lang": "en"`)
}

// An installed app is known by its start address. It has to stay the one of
// 0.15, the directory of the site, also below a path and without a baseUrl.
func TestBuildKeepsTheIdentityOfInstalledApps(t *testing.T) {
	for name, baseURL := range map[string]string{
		"without baseUrl": "",
		"at the root":     "https://musterstadt.test",
		"under a path":    "https://musterstadt.test/calendar",
	} {
		t.Run(name, func(t *testing.T) {
			// Arrange
			instDir, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
			writeFile(t, filepath.Join(instDir, "instance.json"), `{"name":"Testkiez","baseUrl":"`+baseURL+`"}`)
			writeFile(t, filepath.Join(instDir, "data", "events.json"), `{"events":[]}`)
			inst, err := instance.Load(instDir)
			if err != nil {
				t.Fatal(err)
			}

			// Act
			err = Build(t.Context(), inst, coreWeb, out, settings.SiteOptions{}, time.Now, nil)

			// Assert
			if err != nil {
				t.Fatal(err)
			}
			requireContains(t, out, manifestFile, `"start_url": "./"`)
			requireLacks(t, out, manifestFile, `"id"`)
		})
	}
}

func TestBuildLeadsFromTheStartPagesToTheApp(t *testing.T) {
	// Act
	out := buildLanguages(t, "de", "en")

	// Assert: "/" offers every language, "/en/" its own.
	requireContains(t, out, "index.html", `data-versions="de= en=en/"`, `content="0; url=events/"`, `href="en/events/"`)
	// The default language with its code: that language, whatever the browser says.
	requireContains(t, out, "de/index.html", `data-versions="de=../"`, `content="0; url=../events/"`,
		`<link rel="canonical" href="https://musterstadt.test/events/">`)
	requireContains(t, out, "en/index.html", `data-versions="en=../en/"`, `content="0; url=../en/events/"`,
		`<link rel="canonical" href="https://musterstadt.test/en/events/">`)
}

// Only a page of the default language sends a visitor to another one.
func TestBuildDetectsTheLanguageOnPagesWithoutOne(t *testing.T) {
	// Act
	out := buildLanguages(t, "de", "en")

	// Assert
	requireContains(t, out, "events/index.html", `src="../js/language.js" data-language="de" data-versions="en=../en/events/"`)
	requireContains(t, out, "places/hof.html", `data-language="de" data-versions="en=../en/places/hof.html"`)
	for _, file := range []string{"en/events/index.html", "en/places/hof.html", "embed.html", "404.html"} {
		requireLacks(t, out, file, "data-versions")
	}
}

// Links from before v0.16.0, and the default language with its code.
func TestBuildRedirectsOtherAddressesToThoseInUse(t *testing.T) {
	// Act
	out := buildLanguages(t, "de", "en")

	// Assert
	for from, to := range map[string]string{
		"termine/index.html":           "../events/",
		"termine/lesung-1.html":        "../events/lesung-1.html",
		"termine/lesung-0.html":        "../events/lesung-0.html",
		"termine/2030-06/index.html":   "../../events/2030-06/",
		"orte/hof.html":                "../places/hof.html",
		"en/termine/lesung-1.html":     "../../en/events/lesung-1.html",
		"de/termine/lesung-1.html":     "../../events/lesung-1.html",
		"de/orte/index.html":           "../../places/",
		"de/weekend/index.html":        "../../weekend/",
		"de/events/2030-06/index.html": "../../../events/2030-06/",
		"de/embed.html":                "../embed.html",
	} {
		canonical := "https://musterstadt.test/" + strings.TrimLeft(to, "./")
		requireContains(t, out, from, `data-to="`+to+`"`, `url=`+to+`"`, `<link rel="canonical" href="`+canonical+`">`)
	}
}

func TestBuildKeepsTheFormerAddressesOfAnEnglishSite(t *testing.T) {
	// Act
	out := buildLanguages(t, "en")

	// Assert
	requireContains(t, out, "sitemap.xml", "https://musterstadt.test/events/lesung-1.html", "https://musterstadt.test/places/hof.html")
	requireContains(t, out, "termine/index.html", `data-to="../events/"`)
	requireContains(t, out, "orte/hof.html", `data-to="../places/hof.html"`)
	requireMissing(t, out, "de", "en")
}

func TestRewritesLeadToTheAddressesInUse(t *testing.T) {
	former := []Rewrite{{"termine/", "events/"}, {"orte/", "places/"}}
	for name, tt := range map[string]struct {
		language string
		further  []string
		want     []Rewrite
	}{
		"one German language":  {"de-AT", nil, former},
		"one English language": {"", nil, former},
		"German and English": {"de", []string{"en"}, slices.Concat(former, []Rewrite{
			{"en/termine/", "en/events/"}, {"en/orte/", "en/places/"}, {"de/termine/", "events/"}, {"de/orte/", "places/"}, {"de/", ""},
		})},
	} {
		t.Run(name, func(t *testing.T) {
			// Act
			got, err := Rewrites(coreWeb, t.TempDir(), tt.language, tt.further)

			// Assert
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("Rewrites = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestRewritesLeaveWhatTheInstanceHas(t *testing.T) {
	// Arrange
	siteDir := t.TempDir()
	writeFile(t, filepath.Join(siteDir, "orte", "index.html"), "our own page")

	// Act
	got, err := Rewrites(coreWeb, siteDir, "en", nil)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []Rewrite{{"termine/", "events/"}}) {
		t.Errorf("Rewrites = %v, want termine/ only", got)
	}
}
