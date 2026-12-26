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
		"data/translations.de.json": `{"format":1,"language":"de","events":{"lesung-1":{"title":"veraltet"}}}`,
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
	requireContains(t, out, "en/events/film-1.html", `detail__title">Silent film</h1>`, `detail__desc" lang="de">Stumm.</p>`, `"inLanguage":["en","de"]`)
	requireContains(t, out, "en/events/tanz-1.html", `detail__title" lang="de">Tanz</h1>`, `"inLanguage":"de"`)
	requireContains(t, out, "en/events/index.html", `data-translations="en"`, `event-card__title">Reading</h3>`, `event-card__title" lang="de">Tanz</h3>`)
	requireContains(t, out, "en/embed.html", `event-card__title">Reading</h3>`)
	requireContains(t, out, "en/places/hof.html", `detail__desc">A garden.</p>`, `<span lang="de">nur im Sommer</span>`)
	requireContains(t, out, "data/translations.en.json", `"title": "Reading"`, `"description": "A garden."`)
}

func TestBuildLeavesTheDefaultLanguageWithoutTranslations(t *testing.T) {
	// Act
	out := buildTranslated(t, "en")

	// Assert
	requireContains(t, out, "events/lesung-1.html", `detail__title">Lesung</h1>`, `"inLanguage":"de"`)
	requireContains(t, out, "places/hof.html", `Ein Garten.</p>`)
	requireLacks(t, out, "events/index.html", "data-translations", "Reading")
	requireMissing(t, out, "data/translations.de.json")
	requireLacks(t, out, "data/events.json", "Reading")
	requireLacks(t, out, "data/places.json", "A garden.", "translations")
}

// buildMixed builds a site whose default interface language is not that of its
// content: German events, one English one and one with an English description.
func buildMixed(t *testing.T) string {
	t.Helper()
	instDir := t.TempDir()
	for file, body := range map[string]string{
		"instance.json": `{"name":"Testkiez","baseUrl":"https://musterstadt.test","language":"en","languages":["de"],"contentLanguage":"de"}`,
		"data/events.json": `{"events":[
		  {"id":"lesung-1","title":"Lesung","description":"Aus dem Buch.","date":"2030-06-15","location":{"name":"Hof"},"price":{"free":true,"amount":null}},
		  {"id":"tanz-1","title":"Tanz","description":"Im Hof.","date":"2030-06-15","location":{"name":"Hof"},"price":{"free":true,"amount":null}},
		  {"id":"quiz-1","title":"Pub quiz","description":"In teams.","language":"en-GB","date":"2030-06-15","location":{"name":"The Yard"},"price":{"free":true,"amount":null}},
		  {"id":"film-1","title":"Film","description":"A silent one.","descriptionLanguage":"en","date":"2030-06-15","location":{"name":"Hof"},"price":{"free":true,"amount":null}}]}`,
		"data/translations.en.json": `{"format":1,"language":"en","events":{
		  "lesung-1":{"title":"Reading","description":"From the book."},
		  "quiz-1":{"title":"outdated"}}}`,
		"data/translations.de.json": `{"format":1,"language":"de","events":{
		  "tanz-1":{"title":"veraltet"},
		  "quiz-1":{"title":"Kneipenquiz"}}}`,
		"places.json": `{"types":[{"name":"Kultur","icon":["M0 0"]}],"places":[{"id":"hof","name":"Hof","type":"Kultur",
		  "description":"Ein Garten.","translations":{"en":{"description":"A garden."},"de":{"description":"veraltet"}}}]}`,
	} {
		writeFile(t, filepath.Join(instDir, filepath.FromSlash(file)), body)
	}
	inst, err := instance.Load(instDir)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "out")
	opts := settings.SiteOptions{StaticPages: true, Embed: true, Unbundled: true}
	now := func() time.Time { return time.Date(2030, 6, 14, 8, 0, 0, 0, time.UTC) }
	if err := Build(t.Context(), inst, coreWeb, out, opts, now, nil); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestBuildMarksContentThatIsNotInTheDefaultLanguage(t *testing.T) {
	// Act
	out := buildMixed(t)

	// Assert
	requireContains(t, out, "events/index.html", `<html lang="en" data-root="../" data-content-lang="de" data-translations="en"`, `event-card__title">Reading</h3>`, `event-card__title" lang="de">Tanz</h3>`)
	requireContains(t, out, "events/lesung-1.html", `detail__title">Reading</h1>`, `lang="de">Hof</a>`, `"inLanguage":"en"`)
	requireContains(t, out, "events/tanz-1.html", `detail__title" lang="de">Tanz</h1>`, `"inLanguage":"de"`)
	requireContains(t, out, "events/quiz-1.html", `detail__title">Pub quiz</h1>`, `<dd>The Yard`, `"inLanguage":"en-GB"`)
	requireContains(t, out, "events/film-1.html", `detail__title" lang="de">Film</h1>`, `detail__desc">A silent one.</p>`, `"inLanguage":["de","en"]`)
	requireContains(t, out, "places/hof.html", `detail__desc">A garden.</p>`)
	requireContains(t, out, "embed.html", `event-card__title" lang="de">Tanz</h3>`)
}

func TestBuildMarksContentInAnotherLanguageOnThePagesOfTheContentLanguage(t *testing.T) {
	// Act
	out := buildMixed(t)

	// Assert
	requireContains(t, out, "de/events/tanz-1.html", `detail__title">Tanz</h1>`, `"inLanguage":"de"`)
	requireContains(t, out, "de/events/quiz-1.html", `detail__title">Kneipenquiz</h1>`, `detail__desc" lang="en-GB">In teams.</p>`, `<span lang="en-GB">The Yard</span>`)
	requireContains(t, out, "de/events/film-1.html", `detail__title">Film</h1>`, `detail__desc" lang="en">A silent one.</p>`)
	requireContains(t, out, "de/places/hof.html", `detail__desc">Ein Garten.</p>`)
	requireLacks(t, out, "de/events/index.html", "data-content-lang")
	requireLacks(t, out, "data/translations.de.json", "veraltet")
	requireLacks(t, out, "data/translations.en.json", "outdated")
}

func TestBuildDropsTranslationsOfALanguageTheSiteDoesNotOffer(t *testing.T) {
	// Act
	out := buildTranslated(t)

	// Assert
	requireMissing(t, out, "data/translations.en.json")
}

func TestBuildWritesFeedsForALanguageWithTranslatedEvents(t *testing.T) {
	// Act
	out := buildTranslated(t, "en")

	// Assert: the translated texts, the original ones for the rest.
	requireContains(t, out, "en/feeds/all.ics", "SUMMARY:Reading", "DESCRIPTION:From the book.",
		"URL:https://venue.example/en/1", "SUMMARY:Tanz", "SUMMARY:Silent film", "DESCRIPTION:Stumm.")
	requireContains(t, out, "en/feeds/place/hof.ics", "SUMMARY:Reading")
	requireContains(t, out, "feeds/all.ics", "SUMMARY:Lesung", "SUMMARY:Film")
	requireContains(t, out, "en/events/index.html", `data-feeds="en/"`, `href="../../en/feeds/all.ics"`)
	requireContains(t, out, "en/events/lesung-1.html", `href="../../en/feeds/event/lesung-1.ics"`)
	requireContains(t, out, "en/embed.html", `href="../en/feeds/all.ics"`)
	requireContains(t, out, "events/lesung-1.html", `href="../feeds/event/lesung-1.ics"`)
	requireLacks(t, out, "events/index.html", "data-feeds")
	requireContains(t, out, "data/site.json", `"all": "feeds/all.ics"`)
	requireMissing(t, out, "en/kalender")
}

func TestBuildTakesTitleAndDescriptionOfTheLanguageOfThePage(t *testing.T) {
	// Arrange
	instDir, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
	writeFile(t, filepath.Join(instDir, "instance.json"), `{"name":"Testkiez","title":"Events im Kiez",
	  "description":"Was im Kiez los ist.","translations":{"en":{"title":"Events around here","description":"What is on around here."}}}`)
	writeFile(t, filepath.Join(instDir, "data", "events.json"), `{"events":[]}`)
	inst, err := instance.Load(instDir)
	if err != nil {
		t.Fatal(err)
	}
	opts := settings.SiteOptions{Language: "de", Languages: []string{"en"}}

	// Act
	err = Build(t.Context(), inst, coreWeb, out, opts, time.Now, nil)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	requireContains(t, out, "events/index.html", "<title>Events im Kiez</title>", `content="Was im Kiez los ist."`)
	requireContains(t, out, "en/events/index.html", "<title>Events around here</title>", `content="What is on around here."`,
		`property="og:title" content="Events around here"`)
	requireContains(t, out, "en/index.html", "<title>Events around here</title>", `content="What is on around here."`)
	requireContains(t, out, "manifest.webmanifest", `"name": "Events im Kiez"`, `"description": "Was im Kiez los ist."`)
	requireContains(t, out, "en/manifest.webmanifest", `"name": "Events around here"`, `"description": "What is on around here."`)
}
