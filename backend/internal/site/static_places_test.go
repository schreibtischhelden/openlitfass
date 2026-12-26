package site

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/settings"
)

// places.json: data/places.json for the app, places/ pages with the events
// held there, sitemap entries.
func TestBuildPlaces(t *testing.T) {
	webDir, _ := filepath.Abs(filepath.Join("..", "..", "..", "web"))
	root := t.TempDir()
	instDir := filepath.Join(root, "inst")
	tomorrow := testNow.AddDate(0, 0, 1).Format("2006-01-02")
	writeFile(t, filepath.Join(instDir, "instance.json"), `{"name":"Testkiez","baseUrl":"https://musterstadt.test"}`)
	writeFile(t, filepath.Join(instDir, "data", "events.json"), `{"events":[
	  {"id":"film-1","title":"Film am Hof","date":"`+tomorrow+`","startTime":"20:00","location":{"name":"KINO Hof"},"price":{"free":true,"amount":null}},
	  {"id":"anders-1","title":"Woanders","date":"`+tomorrow+`","location":{"name":"Markt"},"price":{"free":true,"amount":null}}]}`)
	writeFile(t, filepath.Join(instDir, "places.json"), `{
	  "types":[{"name":"Kultur","icon":["M0 0"]}],
	  "places":[{"id":"hof","name":"Hof","type":"Kultur","address":"Weg 1, 99999 Musterstadt","lat":52.55,"lon":13.45,"description":"Ein Hof."}]}`)
	inst, err := instance.Load(instDir)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "out")
	if err := Build(t.Context(), inst, webDir, out, settings.SiteOptions{StaticPages: true, Sitemap: true}, fixedNow, nil); err != nil {
		t.Fatal(err)
	}
	if pj := readFile(t, filepath.Join(out, "data", "places.json")); !strings.Contains(pj, `"id": "hof"`) {
		t.Errorf("data/places.json:\n%s", pj)
	}
	page := plainNames(readFile(t, filepath.Join(out, placesDir, "hof.html")))
	for _, want := range []string{"Ein Hof.", "Film am Hof", `href="../events/film-1.html"`, `"@type":"Place"`, "mlat=52.550000"} {
		if !strings.Contains(page, want) {
			t.Errorf("place page lacks %q", want)
		}
	}
	if strings.Contains(page, "Woanders") {
		t.Error("place page lists an event held elsewhere")
	}
	// Map snippet and share button, both bound by js/static-page.js, in the bundle.
	for _, want := range []string{`class="map-snippet" data-lat="52.55" data-lon="13.45"`, `js/static.bundle.js`, `id="staticShare"`} {
		if !strings.Contains(page, want) {
			t.Errorf("place page lacks %q", want)
		}
	}
	// Events take the matched place's coordinates; others get no map.
	if ev := readFile(t, filepath.Join(out, eventsDir, "film-1.html")); !strings.Contains(ev, `data-lat="52.55" data-lon="13.45"`) {
		t.Error("event at a known place lacks the map snippet")
	}
	if ev := readFile(t, filepath.Join(out, eventsDir, "anders-1.html")); strings.Contains(ev, "map-snippet") {
		t.Error("event without coordinates has a map snippet")
	}
	if list := readFile(t, filepath.Join(out, placesDir, "index.html")); !strings.Contains(list, `href="hof.html"`) {
		t.Error("places list lacks the place")
	}
	if sm := readFile(t, filepath.Join(out, "sitemap.xml")); !strings.Contains(sm, "https://musterstadt.test/places/hof.html") {
		t.Error("sitemap lacks the place page")
	}
}

// Place references: an event that names a place (id or ref) belongs to that
// place only, even if another place's match terms fit; data/events.json in
// the built site carries the resolved placeId for the app.
func TestBuildPlaceReferences(t *testing.T) {
	// Arrange
	webDir, _ := filepath.Abs(filepath.Join("..", "..", "..", "web"))
	root := t.TempDir()
	instDir := filepath.Join(root, "inst")
	tomorrow := testNow.AddDate(0, 0, 1).Format("2006-01-02")
	writeFile(t, filepath.Join(instDir, "instance.json"), `{"name":"Testkiez"}`)
	writeFile(t, filepath.Join(instDir, "data", "events.json"), `{"events":[
	  {"id":"rad-1","title":"Radreparatur","date":"`+tomorrow+`","location":{"name":"Haus, Weg 78"},"place":"vow:5809","price":{"free":true,"amount":null}},
	  {"id":"fest-1","title":"Hoffest","date":"`+tomorrow+`","location":{"name":"Haus, Weg 78"},"price":{"free":true,"amount":null}}]}`)
	writeFile(t, filepath.Join(instDir, "places.json"), `{
	  "types":[{"name":"Treff","icon":["M0 0"]}],
	  "places":[
	    {"id":"haus","name":"Haus","type":"Treff","match":["Weg 78"]},
	    {"id":"werkstatt","name":"Werkstatt","type":"Treff","refs":["vow:5809"],"lat":52.55,"lon":13.47}]}`)
	inst, err := instance.Load(instDir)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "out")

	// Act
	err = Build(t.Context(), inst, webDir, out, settings.SiteOptions{StaticPages: true}, fixedNow, nil)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	ej := readFile(t, filepath.Join(out, "data", "events.json"))
	for _, want := range []string{`"placeId": "werkstatt"`, `"placeId": "haus"`} {
		if !strings.Contains(ej, want) {
			t.Errorf("data/events.json lacks %s:\n%s", want, ej)
		}
	}
	if src := readFile(t, filepath.Join(instDir, "data", "events.json")); strings.Contains(src, "placeId") {
		t.Error("build-site changed the instance's data/events.json")
	}
	if page := readFile(t, filepath.Join(out, placesDir, "haus.html")); strings.Contains(page, "Radreparatur") || !strings.Contains(page, "Hoffest") {
		t.Error("haus.html should list only the event without a reference")
	}
	if page := readFile(t, filepath.Join(out, placesDir, "werkstatt.html")); !strings.Contains(page, "Radreparatur") || strings.Contains(page, "Hoffest") {
		t.Error("werkstatt.html should list only the referenced event")
	}
	if ev := readFile(t, filepath.Join(out, eventsDir, "rad-1.html")); !strings.Contains(ev, `data-lat="52.55" data-lon="13.47"`) {
		t.Error("referenced event lacks its place's map snippet")
	}
}

func TestBuildPlaceHours(t *testing.T) {
	// Arrange
	webDir, _ := filepath.Abs(filepath.Join("..", "..", "..", "web"))
	root := t.TempDir()
	instDir := filepath.Join(root, "inst")
	writeFile(t, filepath.Join(instDir, "instance.json"), `{"name":"Testkiez","language":"de","baseUrl":"https://musterstadt.test"}`)
	writeFile(t, filepath.Join(instDir, "holidays.json"), `{"feiertage":["12-25","easter+1"]}`)
	writeFile(t, filepath.Join(instDir, "places.json"), `{
	  "types":[{"name":"Kultur","icon":["M0 0"]}],
	  "publicHolidays":"feiertage",
	  "places":[
	    {"id":"hof","name":"Hof","type":"Kultur","hours":"Mo-Fr 10:00-18:00; PH off"},
	    {"id":"bar","name":"Bar","type":"Kultur","hours":"Tu-Sa 18:00-01:00"}]}`)
	inst, err := instance.Load(instDir)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "out")

	// Act
	err = Build(t.Context(), inst, webDir, out, settings.SiteOptions{StaticPages: true}, fixedNow, nil)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	year := testNow.Year()
	pj := readFile(t, filepath.Join(out, "data", "places.json"))
	for _, want := range []string{`"hoursRules"`, `"hoursView"`, `"Mo–Fr"`, `"geschlossen"`, fmt.Sprintf(`"%d-12-25"`, year), fmt.Sprintf(`"%d-12-25"`, year+1)} {
		if !strings.Contains(pj, want) {
			t.Errorf("data/places.json lacks %s:\n%s", want, pj)
		}
	}
	hof := readFile(t, filepath.Join(out, "places", "hof.html"))
	for _, want := range []string{"Mo–Fr", "10:00–18:00 Uhr", "Feiertage"} {
		if !strings.Contains(hof, want) {
			t.Errorf("hof.html lacks %q", want)
		}
	}
	if strings.Contains(hof, `"openingHours"`) {
		t.Error("hours with PH must not become schema.org openingHours")
	}
	if bar := readFile(t, filepath.Join(out, "places", "bar.html")); !strings.Contains(bar, `"openingHours":["Tu-Sa 18:00-01:00"]`) {
		t.Errorf("bar.html lacks the schema.org openingHours:\n%s", bar)
	}
}

func TestBuildPlaceOrigin(t *testing.T) {
	// Arrange
	webDir, _ := filepath.Abs(filepath.Join("..", "..", "..", "web"))
	root := t.TempDir()
	instDir := filepath.Join(root, "inst")
	writeFile(t, filepath.Join(instDir, "instance.json"), `{"name":"Testkiez","language":"de","baseUrl":"https://musterstadt.test"}`)
	writeFile(t, filepath.Join(instDir, "places.json"), `{
	  "types":[{"name":"Markt","icon":["M0 0"]}],
	  "places":[{"id":"markt","name":"Markt","type":"Markt","hours":"Tu,Fr 09:00-18:00",
	    "description":"Wochenmarkt","url":"https://markt.musterstadt.test/",
	    "origin":{
	      "hours":{"name":"OpenStreetMap","url":"https://www.openstreetmap.org/way/1","checked":"2026-11-22","unconfirmed":true},
	      "description":{"name":"Aushang"}}}]}`)
	inst, err := instance.Load(instDir)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "out")

	// Act
	err = Build(t.Context(), inst, webDir, out, settings.SiteOptions{StaticPages: true}, fixedNow, nil)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if pj := readFile(t, filepath.Join(out, "data", "places.json")); !strings.Contains(pj, `"name": "Aushang"`) {
		t.Errorf("data/places.json lacks the origin:\n%s", pj)
	}
	page := readFile(t, filepath.Join(out, "places", "markt.html"))
	for _, want := range []string{
		`Unbestätigt</span> · Quelle: <a href="https://www.openstreetmap.org/way/1"`,
		", geprüft am 22.11.2026",
		"Beschreibung – Quelle: Aushang",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("markt.html lacks %q:\n%s", want, page)
		}
	}
	if strings.Contains(page, "Website – Quelle") {
		t.Error("markt.html shows a source for the website, which has none")
	}
}

func TestBuildPlaceHoursUnknownHolidayList(t *testing.T) {
	webDir, _ := filepath.Abs(filepath.Join("..", "..", "..", "web"))
	root := t.TempDir()
	instDir := filepath.Join(root, "inst")
	writeFile(t, filepath.Join(instDir, "instance.json"), `{"name":"Testkiez"}`)
	writeFile(t, filepath.Join(instDir, "places.json"), `{"types":[{"name":"Kultur","icon":["M0 0"]}],
	  "publicHolidays":"feiertage","places":[{"id":"hof","name":"Hof","type":"Kultur","hours":"PH off"}]}`)
	inst, err := instance.Load(instDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := Build(t.Context(), inst, webDir, filepath.Join(root, "out"), settings.SiteOptions{}, fixedNow, nil); err == nil || !strings.Contains(err.Error(), "feiertage") {
		t.Errorf("got %v, want an error about the missing day list", err)
	}
}

// The entry of the navigation is there from the start, so the others do not
// move once the app has loaded the places.
func TestNavigationEntryForPlaces(t *testing.T) {
	const hiddenEntry = `id="navPlaces" hidden`
	tests := []struct {
		name   string
		places string
		want   bool
	}{
		{"with places.json", `{"types":[{"name":"Kultur","icon":["M0 0"]}],"places":[{"id":"hof","name":"Hof","type":"Kultur"}]}`, true},
		{"without places.json", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			root := t.TempDir()
			instDir := filepath.Join(root, "inst")
			writeFile(t, filepath.Join(instDir, "instance.json"), `{"name":"Testkiez"}`)
			if tt.places != "" {
				writeFile(t, filepath.Join(instDir, "places.json"), tt.places)
			}
			inst, err := instance.Load(instDir)
			if err != nil {
				t.Fatal(err)
			}
			out := filepath.Join(root, "out")

			// Act
			err = Build(t.Context(), inst, filepath.Join("..", "..", "..", "web"), out, settings.SiteOptions{}, fixedNow, nil)

			// Assert
			if err != nil {
				t.Fatal(err)
			}
			index := readFile(t, filepath.Join(out, eventsDir, "index.html"))
			if got := !strings.Contains(index, hiddenEntry); got != tt.want {
				t.Errorf("navigation entry visible: %v, want %v", got, tt.want)
			}
		})
	}
}

// Coordinates that fetch found for the address of a place put it on the map,
// as long as the address is still the same.
func TestBuildPlacesWithLookedUpCoordinates(t *testing.T) {
	t.Parallel()
	// Arrange
	webDir, _ := filepath.Abs(filepath.Join("..", "..", "..", "web"))
	root := t.TempDir()
	instDir := filepath.Join(root, "inst")
	writeFile(t, filepath.Join(instDir, "instance.json"), `{"name":"Testkiez"}`)
	writeFile(t, filepath.Join(instDir, "data", "events.json"), `{"events":[]}`)
	writeFile(t, filepath.Join(instDir, "places.json"), `{
	  "types":[{"name":"Kultur","icon":["M0 0"]}],
	  "places":[{"id":"hof","name":"Hof","type":"Kultur","address":"Musterstraße 4"},{"id":"neu","name":"Neu","type":"Kultur","address":"Musterstraße 6"}]}`)
	writeFile(t, filepath.Join(instDir, "data", "place-coordinates.json"), `{
	  "hof":{"address":"Musterstraße 4","lat":52.55,"lon":13.45},
	  "neu":{"address":"Musterstraße 5","lat":52.56,"lon":13.46}}`)
	inst, err := instance.Load(instDir)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "out")

	// Act
	if err := Build(t.Context(), inst, webDir, out, settings.SiteOptions{}, fixedNow, nil); err != nil {
		t.Fatal(err)
	}

	// Assert
	pj := readFile(t, filepath.Join(out, "data", "places.json"))
	if !strings.Contains(pj, `"lat": 52.55`) || strings.Contains(pj, "52.56") {
		t.Errorf("data/places.json:\n%s", pj)
	}
	if _, err := os.Stat(filepath.Join(out, "data", "place-coordinates.json")); err == nil {
		t.Error("the file of fetch is not part of the site")
	}
}
