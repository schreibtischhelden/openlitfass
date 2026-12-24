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
		`{"name":"Testkiez","baseUrl":"https://example.org","imprintUrl":"impressum.html"}`)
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
	if err := Build(inst, coreWeb, out, opts, func() time.Time { return now }, nil); err != nil {
		t.Fatal(err)
	}
	return out
}

func requireContains(t *testing.T, out, file string, wants ...string) {
	t.Helper()
	body := readFile(t, filepath.Join(out, filepath.FromSlash(file)))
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

func TestBuildInOneGermanLanguageHasNoPrefixesRedirectsOrDetection(t *testing.T) {
	// Act
	out := buildLanguages(t, "de")

	// Assert
	requireContains(t, out, "termine/lesung-1.html", `href="https://example.org/termine/lesung-1.html"`)
	requireMissing(t, out, "en", "de", "events", "places", "js/language.js", "js/redirect.js")
	for _, file := range []string{"index.html", "termine/lesung-1.html", "sw.js"} {
		body := readFile(t, filepath.Join(out, filepath.FromSlash(file)))
		for _, unwanted := range []string{"language.js", "data-root", "data-versions", `id="languages"`, "en/manifest"} {
			if strings.Contains(body, unwanted) {
				t.Errorf("%s contains %q", file, unwanted)
			}
		}
	}
}

func TestBuildWritesEveryFurtherLanguageBelowItsPrefix(t *testing.T) {
	// Act
	out := buildLanguages(t, "de", "en")

	// Assert: the default language stays where it was and offers the other one.
	requireContains(t, out, "index.html", `<html lang="de">`, `data-language="de" data-versions="en=en/"`,
		`href="en/" hreflang="en" lang="en">English</a>`)
	requireContains(t, out, "termine/lesung-1.html", `data-versions="en=../en/events/lesung-1.html"`)
	requireContains(t, out, "orte/hof.html", `data-versions="en=../en/places/hof.html"`)
	// The further one has its own words, shared files from the root, no detection.
	requireContains(t, out, "en/index.html", `<html lang="en" data-root="../" data-content-lang="de">`, `href="../css/style.css"`,
		`href="https://example.org/en/"`, `href="events/lesung-1.html"`, `href="../" hreflang="de" lang="de">Deutsch</a>`)
	requireContains(t, out, "en/events/lesung-1.html", `href="https://example.org/en/events/lesung-1.html"`,
		`href="../events/"`, `href="../../css/style.css"`, `href="../../impressum.html"`,
		`href="../../termine/lesung-1.html" hreflang="de"`)
	requireContains(t, out, "en/places/hof.html", "Mon", `href="../events/lesung-1.html"`)
	requireContains(t, out, "en/embed.html", `href="../css/embed.css"`, `href="../kalender/alle.ics"`)
	requireContains(t, out, "en/manifest.webmanifest", `"lang": "en"`, `"scope": "../"`, `"src": "../favicon.svg"`)
	requireContains(t, out, "en/events/lesung-0.html", "url=lesung-1.html")
	requireContains(t, out, "data/places.json", `"hoursViews"`, "Mon")
	requireContains(t, out, "sw.js", `"en/",`, `"en/manifest.webmanifest"`, `"js/language.js"`)
	for _, file := range []string{"en/index.html", "en/events/lesung-1.html"} {
		if body := readFile(t, filepath.Join(out, filepath.FromSlash(file))); strings.Contains(body, "language.js") {
			t.Errorf("%s loads language.js", file)
		}
	}
	requireMissing(t, out, "en/data", "en/kalender", "events")
}

func TestBuildRedirectsThePrefixedDefaultLanguage(t *testing.T) {
	// Act
	out := buildLanguages(t, "de", "en")

	// Assert
	requireContains(t, out, "de/index.html", `data-to="../"`, `content="0; url=../"`, `href="https://example.org/"`)
	requireContains(t, out, "de/embed.html", `data-to="../embed.html"`)
	requireContains(t, out, "de/termine/index.html", `data-to="../../termine/"`)
	requireContains(t, out, "de/termine/lesung-1.html", `data-to="../../termine/lesung-1.html"`,
		`src="../../js/redirect.js"`, `href="https://example.org/termine/lesung-1.html"`)
	requireContains(t, out, "de/orte/hof.html", `data-to="../../orte/hof.html"`)
}

// Before the paths followed the language, every site had termine/ and orte/.
func TestBuildKeepsTheFormerAddressesOfAnEnglishSite(t *testing.T) {
	// Act
	out := buildLanguages(t, "en")

	// Assert
	requireContains(t, out, "events/lesung-1.html", `href="https://example.org/events/lesung-1.html"`)
	requireContains(t, out, "sitemap.xml", "https://example.org/events/lesung-1.html", "https://example.org/places/hof.html")
	requireContains(t, out, "termine/index.html", `data-to="../events/"`)
	requireContains(t, out, "termine/lesung-1.html", `data-to="../events/lesung-1.html"`)
	requireContains(t, out, "termine/lesung-0.html", `data-to="../events/lesung-0.html"`)
	requireContains(t, out, "orte/hof.html", `data-to="../places/hof.html"`)
	requireMissing(t, out, "de", "en", "js/language.js")
}

func TestRewritesLeadToTheAddressesInUse(t *testing.T) {
	for name, tt := range map[string]struct {
		language string
		further  []string
		want     []Rewrite
	}{
		"one German language":  {"de-AT", nil, nil},
		"German and English":   {"de", []string{"en"}, []Rewrite{{From: "de/"}}},
		"one English language": {"", nil, []Rewrite{{From: "termine/", To: "events/"}, {From: "orte/", To: "places/"}}},
		"English and German": {"en", []string{"de"}, []Rewrite{
			{From: "en/"}, {From: "termine/", To: "events/"}, {From: "orte/", To: "places/"}}},
	} {
		t.Run(name, func(t *testing.T) {
			// Act
			got, err := Rewrites(coreWeb, tt.language, tt.further)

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

func TestDirsOfRefusesAWordThatIsNoDirectory(t *testing.T) {
	for _, word := range []string{"data", "en", "a/b", "..", "Events"} {
		t.Run(word, func(t *testing.T) {
			// Arrange
			web := t.TempDir()
			writeFile(t, filepath.Join(web, "locales", "en.json"), `{"backend.path.events":"`+word+`"}`)

			// Act
			_, err := Rewrites(web, "en", nil)

			// Assert
			if err == nil {
				t.Errorf("%q accepted as directory", word)
			}
		})
	}
}

func TestBuildListsEveryLanguageOfThePageForTheScripts(t *testing.T) {
	// Act
	out := buildLanguages(t, "de", "en")

	// Assert
	requireContains(t, out, "index.html",
		`<script type="application/json" id="languages">[{"lang":"de","name":"Deutsch","url":"./","current":true},{"lang":"en","name":"English","url":"en/"}]</script>`)
	requireContains(t, out, "en/index.html",
		`<script type="application/json" id="languages">[{"lang":"de","name":"Deutsch","url":"../"},{"lang":"en","name":"English","url":"../en/","current":true}]</script>`)
}
