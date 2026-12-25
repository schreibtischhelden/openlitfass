package site

import (
	"path/filepath"
	"testing"
	"time"

	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/settings"
)

// buildTranslated builds a German site with an event and a place that have
// English texts and an event that has none.
func buildTranslated(t *testing.T, further ...string) string {
	t.Helper()
	instDir := t.TempDir()
	for file, body := range map[string]string{
		"instance.json": `{"name":"Testkiez","baseUrl":"https://musterstadt.test"}`,
		"data/events.json": `{"events":[
		  {"id":"lesung-1","aliases":["lesung-0"],"title":"Lesung","description":"Aus dem Buch.","url":"https://venue.example/1","date":"2030-06-15","location":{"name":"Hof"},"price":{"free":true,"amount":null}},
		  {"id":"tanz-1","title":"Tanz","description":"Im Hof.","date":"2030-06-15","location":{"name":"Hof"},"price":{"free":true,"amount":null}},
		  {"id":"film-1","title":"Film","description":"Stumm.","date":"2030-06-15","location":{"name":"Hof"},"price":{"free":true,"amount":null}}]}`,
		"data/translations.en.json": `{"format":1,"language":"en","events":{
		  "lesung-1":{"title":"Reading","description":"From the book.","url":"https://venue.example/en/1"},
		  "film-1":{"title":"Silent film"}}}`,
		"places.json": `{"types":[{"name":"Kultur","icon":["M0 0"]}],"places":[{"id":"hof","name":"Hof","type":"Kultur",
		  "description":"Ein Garten.","season":"nur im Sommer","translations":{"en":{"description":"A garden."}}}]}`,
	} {
		writeFile(t, filepath.Join(instDir, filepath.FromSlash(file)), body)
	}
	inst, err := instance.Load(instDir)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "out")
	opts := settings.SiteOptions{StaticPages: true, Embed: true, Unbundled: true, Language: "de", Languages: further}
	now := func() time.Time { return time.Date(2030, 6, 14, 8, 0, 0, 0, time.UTC) }
	if err := Build(t.Context(), inst, coreWeb, out, opts, now, nil); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestBuildShowsTranslationsOnThePagesOfTheirLanguage(t *testing.T) {
	// Act
	out := buildTranslated(t, "en")

	// Assert: translated texts are in the language of the page, the others
	// are marked with that of the content.
	requireContains(t, out, "en/events/lesung-1.html", `detail__title">Reading</h1>`, `detail__desc">From the book.</p>`,
		`href="https://venue.example/en/1"`, `"inLanguage":"en"`)
	requireContains(t, out, "en/events/lesung-0.html", `lesung-1.html">Reading</a>`)
	requireContains(t, out, "en/events/film-1.html", `detail__title">Silent film</h1>`, `detail__desc" lang="de">Stumm.</p>`, `"inLanguage":["de","en"]`)
	requireContains(t, out, "en/events/tanz-1.html", `detail__title" lang="de">Tanz</h1>`, `"inLanguage":"de"`)
	requireContains(t, out, "en/index.html", `data-translations="en"`, `event-card__title">Reading</h3>`, `event-card__title" lang="de">Tanz</h3>`)
	requireContains(t, out, "en/embed.html", `event-card__title">Reading</h3>`)
	requireContains(t, out, "en/places/hof.html", `detail__desc">A garden.</p>`, `<span lang="de">nur im Sommer</span>`)
	requireContains(t, out, "data/translations.en.json", `"title": "Reading"`, `"description": "A garden."`)
}

func TestBuildLeavesTheDefaultLanguageWithoutTranslations(t *testing.T) {
	// Act
	out := buildTranslated(t, "en")

	// Assert
	requireContains(t, out, "termine/lesung-1.html", `detail__title">Lesung</h1>`, `"inLanguage":"de"`)
	requireContains(t, out, "orte/hof.html", `Ein Garten.</p>`)
	requireLacks(t, out, "index.html", "data-translations", "Reading")
	requireLacks(t, out, "data/events.json", "Reading")
	requireLacks(t, out, "data/places.json", "A garden.", "translations")
}

func TestBuildDropsTranslationsOfALanguageTheSiteDoesNotOffer(t *testing.T) {
	// Act
	out := buildTranslated(t)

	// Assert
	requireMissing(t, out, "data/translations.en.json")
}
