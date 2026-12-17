package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/model"
)

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestBuildSiteStaticPages(t *testing.T) {
	webDir, err := filepath.Abs(filepath.Join("..", "..", "..", "web"))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	instDir := filepath.Join(root, "inst")
	tomorrow := time.Now().In(model.Local).AddDate(0, 0, 1).Format("2006-01-02")
	writeFile(t, filepath.Join(instDir, "instance.json"),
		`{"name":"Testkiez","baseUrl":"https://example.org/","imprintUrl":"impressum.html"}`)
	writeFile(t, filepath.Join(instDir, "data", "events.json"), `{"events":[
	  {"id":"lesung-abc123","title":"Lesung <im> Hof","description":"Mehr: https://example.org/x","category":"Kultur",
	   "date":"`+tomorrow+`","startTime":"19:00","endTime":"21:00","location":{"name":"Hof","address":"Weg 1"},
	   "price":{"free":true,"amount":null},"cancelled":true,"image":"https://quelle.example/bild.jpg?a=1&b=2"},
	  {"id":"ohne-bild","title":"Ohne Bild","date":"`+tomorrow+`","location":{"name":""},"price":{"free":false,"amount":null}},
	  {"id":"alt-1","title":"Vorbei","date":"2000-01-01","location":{"name":""},"price":{"free":false,"amount":null}},
	  {"id":"../boese","title":"Böse ID","date":"`+tomorrow+`","location":{"name":""},"price":{"free":false,"amount":null}}
	]}`)
	inst, err := instance.Load(instDir)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "out")
	if err := BuildSite(inst, webDir, out, SiteOptions{StaticPages: true, Sitemap: true}); err != nil {
		t.Fatal(err)
	}

	page := readFile(t, filepath.Join(out, StaticDir, "lesung-abc123.html"))
	for _, want := range []string{
		"Lesung &lt;im&gt; Hof",
		`<link rel="canonical" href="https://example.org/termine/lesung-abc123.html">`,
		`"@type":"Event"`,
		`EventCancelled`,
		`"isAccessibleForFree":true`,
		`href="../#lesung-abc123"`,
		`href="../impressum.html"`,
		`<meta property="og:image" content="https://quelle.example/bild.jpg?a=1&amp;b=2">`,
		`<meta name="twitter:card" content="summary_large_image">`,
		`"image":"https://quelle.example/bild.jpg?a=1`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("event page lacks %q", want)
		}
	}
	plain := readFile(t, filepath.Join(out, StaticDir, "ohne-bild.html"))
	if strings.Contains(plain, "og:image") || !strings.Contains(plain, `<meta name="twitter:card" content="summary">`) {
		t.Error("event page without image must stay at twitter:card summary without og:image")
	}

	list := readFile(t, filepath.Join(out, StaticDir, "index.html"))
	if !strings.Contains(list, `href="lesung-abc123.html"`) || strings.Contains(list, "Vorbei") || strings.Contains(list, "Böse") {
		t.Errorf("list page has wrong events:\n%s", list)
	}
	for _, name := range []string{"alt-1.html", "boese.html"} {
		if _, err := os.Stat(filepath.Join(out, StaticDir, name)); err == nil {
			t.Errorf("%s should not exist", name)
		}
	}
	if _, err := os.Stat(filepath.Join(out, "templates")); err == nil {
		t.Error("templates/ must not be copied to the output")
	}
	if _, err := os.Stat(filepath.Join(out, "js", "distance.test.js")); err == nil {
		t.Error("front-end tests must not be copied to the output")
	}
	for _, js := range []string{"distance.js", "price.js"} {
		if _, err := os.Stat(filepath.Join(out, "js", js)); err != nil {
			t.Errorf("js/%s missing from the output: %v", js, err)
		}
	}

	sm := readFile(t, filepath.Join(out, "sitemap.xml"))
	if !strings.Contains(sm, "<loc>https://example.org/termine/lesung-abc123.html</loc>") || !strings.Contains(sm, "<loc>https://example.org/</loc>") {
		t.Errorf("sitemap:\n%s", sm)
	}
	// Plain sitemap: no stylesheet, so browsers show their XML tree view.
	if strings.Contains(sm, "xml-stylesheet") || strings.Contains(sm, "urn:openlitfass") {
		t.Errorf("sitemap should be plain sitemaps.org XML:\n%s", sm)
	}
	if rb := readFile(t, filepath.Join(out, "robots.txt")); !strings.Contains(rb, "Sitemap: https://example.org/sitemap.xml") {
		t.Errorf("robots.txt:\n%s", rb)
	}
	idx := readFile(t, filepath.Join(out, "index.html"))
	if !strings.Contains(idx, `<link rel="canonical" href="https://example.org/">`) {
		t.Error("index.html lacks canonical link")
	}
	// No event today: the start page pre-renders the next day with events.
	if !strings.Contains(idx, `href="termine/lesung-abc123.html"`) || !strings.Contains(idx, "Lesung &lt;im&gt; Hof") || strings.Contains(idx, "Heute ·") {
		t.Error("index.html lacks the pre-rendered next day")
	}
}

func TestBuildSiteWithoutBaseURLHasNoSitemap(t *testing.T) {
	webDir, _ := filepath.Abs(filepath.Join("..", "..", "..", "web"))
	root := t.TempDir()
	instDir := filepath.Join(root, "inst")
	writeFile(t, filepath.Join(instDir, "instance.json"), `{"name":"Ohne URL"}`)
	inst, err := instance.Load(instDir)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "out")
	if err := BuildSite(inst, webDir, out, SiteOptions{StaticPages: true, Sitemap: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "sitemap.xml")); err == nil {
		t.Error("sitemap.xml without baseUrl")
	}
	if _, err := os.Stat(filepath.Join(out, StaticDir, "index.html")); err != nil {
		t.Error("list page missing")
	}
}

// Default (no OL_STATIC_PAGES / OL_SITEMAP_GENERATOR): no SEO extras.
func TestBuildSiteDefaultsWithoutExtras(t *testing.T) {
	webDir, _ := filepath.Abs(filepath.Join("..", "..", "..", "web"))
	root := t.TempDir()
	instDir := filepath.Join(root, "inst")
	tomorrow := time.Now().In(model.Local).AddDate(0, 0, 1).Format("2006-01-02")
	writeFile(t, filepath.Join(instDir, "instance.json"), `{"name":"Schlicht","baseUrl":"https://example.org"}`)
	writeFile(t, filepath.Join(instDir, "data", "events.json"), `{"events":[
	  {"id":"lesung-abc123","title":"Lesung","date":"`+tomorrow+`","location":{"name":""},"price":{"free":true,"amount":null}}]}`)
	inst, err := instance.Load(instDir)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "out")
	if err := BuildSite(inst, webDir, out, SiteOptions{}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{StaticDir, "sitemap.xml", "robots.txt"} {
		if _, err := os.Stat(filepath.Join(out, name)); err == nil {
			t.Errorf("%s should not exist by default", name)
		}
	}
	if idx := readFile(t, filepath.Join(out, "index.html")); strings.Contains(idx, "lesung-abc123") || strings.Contains(idx, StaticDir+"/") {
		t.Error("index.html should not pre-render or link static pages by default")
	}
	if idx := readFile(t, filepath.Join(out, "index.html")); strings.Contains(idx, CustomScriptFile) {
		t.Errorf("index.html should not load %s without site/%s", CustomScriptFile, CustomScriptFile)
	}
}

func TestBuildSiteCustomScript(t *testing.T) {
	// Arrange
	webDir, _ := filepath.Abs(filepath.Join("..", "..", "..", "web"))
	root := t.TempDir()
	instDir := filepath.Join(root, "inst")
	tomorrow := time.Now().In(model.Local).AddDate(0, 0, 1).Format("2006-01-02")
	writeFile(t, filepath.Join(instDir, "instance.json"), `{"name":"Zählkiez"}`)
	writeFile(t, filepath.Join(instDir, "site", CustomScriptFile), `console.log("hi")`)
	writeFile(t, filepath.Join(instDir, "data", "events.json"), `{"events":[
	  {"id":"lesung-abc123","title":"Lesung","date":"`+tomorrow+`","location":{"name":""},"price":{"free":true,"amount":null}}]}`)
	inst, err := instance.Load(instDir)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "out")

	// Act
	if err := BuildSite(inst, webDir, out, SiteOptions{StaticPages: true}); err != nil {
		t.Fatal(err)
	}

	// Assert
	if got := readFile(t, filepath.Join(out, CustomScriptFile)); got != `console.log("hi")` {
		t.Errorf("%s not copied: %q", CustomScriptFile, got)
	}
	for file, want := range map[string]string{
		"index.html":                                   `<script src="custom-script.js" defer></script>`,
		filepath.Join(StaticDir, "index.html"):         `<script src="../custom-script.js" defer></script>`,
		filepath.Join(StaticDir, "lesung-abc123.html"): `<script src="../custom-script.js" defer></script>`,
	} {
		if page := readFile(t, filepath.Join(out, file)); !strings.Contains(page, want) {
			t.Errorf("%s: missing %s", file, want)
		}
	}
}

func TestSitemapWithoutStaticPagesListsOnlyStart(t *testing.T) {
	webDir, _ := filepath.Abs(filepath.Join("..", "..", "..", "web"))
	root := t.TempDir()
	instDir := filepath.Join(root, "inst")
	writeFile(t, filepath.Join(instDir, "instance.json"), `{"name":"Nur Sitemap","baseUrl":"https://example.org"}`)
	inst, err := instance.Load(instDir)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "out")
	if err := BuildSite(inst, webDir, out, SiteOptions{Sitemap: true}); err != nil {
		t.Fatal(err)
	}
	sm := readFile(t, filepath.Join(out, "sitemap.xml"))
	if !strings.Contains(sm, "<loc>https://example.org/</loc>") || strings.Contains(sm, StaticDir) {
		t.Errorf("sitemap:\n%s", sm)
	}
}

func TestEnvBool(t *testing.T) {
	for v, want := range map[string]bool{"": false, "true": true, "1": true, "false": false, "ja": false} {
		t.Setenv("OL_TEST_BOOL", v)
		if got := EnvBool("OL_TEST_BOOL", false); got != want {
			t.Errorf("EnvBool(%q) = %t, want %t", v, got, want)
		}
	}
}

// places.json: data/places.json for the app, orte/ pages with the events
// held there, sitemap entries.
func TestBuildSitePlaces(t *testing.T) {
	webDir, _ := filepath.Abs(filepath.Join("..", "..", "..", "web"))
	root := t.TempDir()
	instDir := filepath.Join(root, "inst")
	tomorrow := time.Now().In(model.Local).AddDate(0, 0, 1).Format("2006-01-02")
	writeFile(t, filepath.Join(instDir, "instance.json"), `{"name":"Testkiez","baseUrl":"https://example.org"}`)
	writeFile(t, filepath.Join(instDir, "data", "events.json"), `{"events":[
	  {"id":"film-1","title":"Film am Hof","date":"`+tomorrow+`","startTime":"20:00","location":{"name":"KINO Hof"},"price":{"free":true,"amount":null}},
	  {"id":"anders-1","title":"Woanders","date":"`+tomorrow+`","location":{"name":"Markt"},"price":{"free":true,"amount":null}}]}`)
	writeFile(t, filepath.Join(instDir, "places.json"), `{
	  "types":[{"name":"Kultur","icon":["M0 0"]}],
	  "places":[{"id":"hof","name":"Hof","type":"Kultur","address":"Weg 1, 13086 Berlin","lat":52.55,"lon":13.45,"description":"Ein Hof."}]}`)
	inst, err := instance.Load(instDir)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "out")
	if err := BuildSite(inst, webDir, out, SiteOptions{StaticPages: true, Sitemap: true}); err != nil {
		t.Fatal(err)
	}
	if pj := readFile(t, filepath.Join(out, "data", "places.json")); !strings.Contains(pj, `"id": "hof"`) {
		t.Errorf("data/places.json:\n%s", pj)
	}
	page := readFile(t, filepath.Join(out, PlacesDir, "hof.html"))
	for _, want := range []string{"Ein Hof.", "Film am Hof", `href="../termine/film-1.html"`, `"@type":"Place"`, "mlat=52.550000"} {
		if !strings.Contains(page, want) {
			t.Errorf("place page lacks %q", want)
		}
	}
	if strings.Contains(page, "Woanders") {
		t.Error("place page lists an event held elsewhere")
	}
	// Map snippet (loaded on request by js/map.js) and share button.
	for _, want := range []string{`class="map-snippet" data-lat="52.55" data-lon="13.45"`, `js/map.js`, `id="staticShare"`} {
		if !strings.Contains(page, want) {
			t.Errorf("place page lacks %q", want)
		}
	}
	// Events take the matched place's coordinates; others get no map.
	if ev := readFile(t, filepath.Join(out, StaticDir, "film-1.html")); !strings.Contains(ev, `data-lat="52.55" data-lon="13.45"`) {
		t.Error("event at a known place lacks the map snippet")
	}
	if ev := readFile(t, filepath.Join(out, StaticDir, "anders-1.html")); strings.Contains(ev, "map-snippet") || strings.Contains(ev, "map.js") {
		t.Error("event without coordinates has a map snippet")
	}
	if list := readFile(t, filepath.Join(out, PlacesDir, "index.html")); !strings.Contains(list, `href="hof.html"`) {
		t.Error("places list lacks the place")
	}
	if sm := readFile(t, filepath.Join(out, "sitemap.xml")); !strings.Contains(sm, "https://example.org/orte/hof.html") {
		t.Error("sitemap lacks the place page")
	}
}

// Place references: an event that names a place (id or ref) belongs to that
// place only, even if another place's match terms fit; data/events.json in
// the built site carries the resolved placeId for the app.
func TestBuildSitePlaceReferences(t *testing.T) {
	// Arrange
	webDir, _ := filepath.Abs(filepath.Join("..", "..", "..", "web"))
	root := t.TempDir()
	instDir := filepath.Join(root, "inst")
	tomorrow := time.Now().In(model.Local).AddDate(0, 0, 1).Format("2006-01-02")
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
	err = BuildSite(inst, webDir, out, SiteOptions{StaticPages: true})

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
	if page := readFile(t, filepath.Join(out, PlacesDir, "haus.html")); strings.Contains(page, "Radreparatur") || !strings.Contains(page, "Hoffest") {
		t.Error("haus.html should list only the event without a reference")
	}
	if page := readFile(t, filepath.Join(out, PlacesDir, "werkstatt.html")); !strings.Contains(page, "Radreparatur") || strings.Contains(page, "Hoffest") {
		t.Error("werkstatt.html should list only the referenced event")
	}
	if ev := readFile(t, filepath.Join(out, StaticDir, "rad-1.html")); !strings.Contains(ev, `data-lat="52.55" data-lon="13.47"`) {
		t.Error("referenced event lacks its place's map snippet")
	}
}

func TestBuildSiteWritesAliasPages(t *testing.T) {
	// Arrange
	webDir, err := filepath.Abs(filepath.Join("..", "..", "..", "web"))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	instDir := filepath.Join(root, "inst")
	tomorrow := time.Now().In(model.Local).AddDate(0, 0, 1).Format("2006-01-02")
	writeFile(t, filepath.Join(instDir, "instance.json"), `{"name":"Testkiez","baseUrl":"https://example.org"}`)
	writeFile(t, filepath.Join(instDir, "data", "events.json"), `{"events":[
	  {"id":"sweeney-todd-1a2b3c4d","title":"Sweeney Todd","date":"`+tomorrow+`","startTime":"19:30",
	   "location":{"name":"Theater"},"price":{"free":false,"amount":null},
	   "aliases":["sweeney-todd-kaisersaal-spezial-5e6f7a8b","index","../boese"]}
	]}`)
	inst, err := instance.Load(instDir)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "out")

	// Act
	if err := BuildSite(inst, webDir, out, SiteOptions{StaticPages: true, Sitemap: true}); err != nil {
		t.Fatal(err)
	}

	// Assert
	page := readFile(t, filepath.Join(out, StaticDir, "sweeney-todd-kaisersaal-spezial-5e6f7a8b.html"))
	for _, want := range []string{
		`<meta http-equiv="refresh" content="0; url=sweeney-todd-1a2b3c4d.html">`,
		`<link rel="canonical" href="https://example.org/termine/sweeney-todd-1a2b3c4d.html">`,
		`<meta name="robots" content="noindex">`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("alias page lacks %q:\n%s", want, page)
		}
	}
	if list := readFile(t, filepath.Join(out, StaticDir, "index.html")); strings.Contains(list, "refresh") {
		t.Error("an alias must not overwrite the list page")
	}
	if sm := readFile(t, filepath.Join(out, "sitemap.xml")); strings.Contains(sm, "kaisersaal") {
		t.Errorf("sitemap must list only the event's own page:\n%s", sm)
	}
}

func TestBuildSitePlaceHours(t *testing.T) {
	// Arrange
	webDir, _ := filepath.Abs(filepath.Join("..", "..", "..", "web"))
	root := t.TempDir()
	instDir := filepath.Join(root, "inst")
	writeFile(t, filepath.Join(instDir, "instance.json"), `{"name":"Testkiez","baseUrl":"https://example.org"}`)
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
	err = BuildSite(inst, webDir, out, SiteOptions{StaticPages: true})

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	year := time.Now().In(model.Local).Year()
	pj := readFile(t, filepath.Join(out, "data", "places.json"))
	for _, want := range []string{`"hoursRules"`, `"hoursView"`, fmt.Sprintf(`"%d-12-25"`, year), fmt.Sprintf(`"%d-12-25"`, year+1)} {
		if !strings.Contains(pj, want) {
			t.Errorf("data/places.json lacks %s:\n%s", want, pj)
		}
	}
	hof := readFile(t, filepath.Join(out, PlacesDir, "hof.html"))
	for _, want := range []string{"Mo–Fr", "10:00–18:00 Uhr", "Feiertage"} {
		if !strings.Contains(hof, want) {
			t.Errorf("hof.html lacks %q", want)
		}
	}
	if strings.Contains(hof, `"openingHours"`) {
		t.Error("hours with PH must not become schema.org openingHours")
	}
	if bar := readFile(t, filepath.Join(out, PlacesDir, "bar.html")); !strings.Contains(bar, `"openingHours":["Tu-Sa 18:00-01:00"]`) {
		t.Errorf("bar.html lacks the schema.org openingHours:\n%s", bar)
	}
}

func TestBuildSitePlaceOrigin(t *testing.T) {
	// Arrange
	webDir, _ := filepath.Abs(filepath.Join("..", "..", "..", "web"))
	root := t.TempDir()
	instDir := filepath.Join(root, "inst")
	writeFile(t, filepath.Join(instDir, "instance.json"), `{"name":"Testkiez","baseUrl":"https://example.org"}`)
	writeFile(t, filepath.Join(instDir, "places.json"), `{
	  "types":[{"name":"Markt","icon":["M0 0"]}],
	  "places":[{"id":"markt","name":"Markt","type":"Markt","hours":"Tu,Fr 09:00-18:00",
	    "description":"Wochenmarkt","url":"https://markt.example.org/",
	    "origin":{
	      "hours":{"name":"OpenStreetMap","url":"https://www.openstreetmap.org/way/1","checked":"2026-11-22","unconfirmed":true},
	      "description":{"name":"Aushang"}}}]}`)
	inst, err := instance.Load(instDir)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "out")

	// Act
	err = BuildSite(inst, webDir, out, SiteOptions{StaticPages: true})

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if pj := readFile(t, filepath.Join(out, "data", "places.json")); !strings.Contains(pj, `"name": "Aushang"`) {
		t.Errorf("data/places.json lacks the origin:\n%s", pj)
	}
	page := readFile(t, filepath.Join(out, PlacesDir, "markt.html"))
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

func TestBuildSitePlaceHoursUnknownHolidayList(t *testing.T) {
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
	if err := BuildSite(inst, webDir, filepath.Join(root, "out"), SiteOptions{}); err == nil || !strings.Contains(err.Error(), "feiertage") {
		t.Errorf("got %v, want an error about the missing day list", err)
	}
}

func TestEventJSONLDStatusAndAvailability(t *testing.T) {
	price := 12.5
	tests := []struct {
		name         string
		ev           model.Event
		status       string
		availability string // "" = no offers
	}{
		{"scheduled without price", model.Event{Title: "a", Date: "2026-12-20"}, "EventScheduled", ""},
		{"sold out with price", model.Event{Title: "b", Date: "2026-12-20", SoldOut: true, Price: model.Price{Amount: &price}}, "EventScheduled", "https://schema.org/SoldOut"},
		{"sold out without price", model.Event{Title: "c", Date: "2026-12-20", SoldOut: true}, "EventScheduled", "https://schema.org/SoldOut"},
		{"cancelled", model.Event{Title: "d", Date: "2026-12-20", Cancelled: true}, "EventCancelled", ""},
		{"postponed", model.Event{Title: "e", Date: "2026-12-20", Cancelled: true, Postponed: true}, "EventPostponed", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			ld := eventJSONLD(staticEvent{Event: tt.ev}, "")

			// Assert
			if ld["eventStatus"] != "https://schema.org/"+tt.status {
				t.Errorf("eventStatus = %v, want %s", ld["eventStatus"], tt.status)
			}
			offer, _ := ld["offers"].(map[string]any)
			if tt.availability == "" {
				if offer != nil && offer["availability"] != nil {
					t.Errorf("unexpected availability: %v", offer)
				}
				return
			}
			if offer == nil || offer["availability"] != tt.availability {
				t.Errorf("offers = %v, want availability %s", offer, tt.availability)
			}
		})
	}
}

func TestPriceTextAndOffers(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	tests := []struct {
		name      string
		price     model.Price
		soldOut   bool
		wantText  string
		wantOffer string // JSON of ld["offers"], "" = none
	}{
		{"unknown", model.Price{}, false, "", ""},
		{"free", model.Price{Free: true}, false, "kostenlos", ""},
		{"amount", model.Price{Amount: f(12)}, false, "12 €", `{"@type":"Offer","price":12,"priceCurrency":"EUR","url":"https://x.example/e"}`},
		{"advance", model.Price{Advance: f(11.34)}, false, "VVK 11,34 €", `{"@type":"Offer","name":"Vorverkauf","price":11.34,"priceCurrency":"EUR","url":"https://x.example/e"}`},
		{"door", model.Price{Door: f(15)}, false, "AK 15 €", `{"@type":"Offer","name":"Abendkasse","price":15,"priceCurrency":"EUR","url":"https://x.example/e"}`},
		{
			"advance and door, sold out", model.Price{Advance: f(11.34), Door: f(15)}, true, "VVK 11,34 € · AK 15 €",
			`[{"@type":"Offer","availability":"https://schema.org/SoldOut","name":"Vorverkauf","price":11.34,"priceCurrency":"EUR","url":"https://x.example/e"},` +
				`{"@type":"Offer","availability":"https://schema.org/SoldOut","name":"Abendkasse","price":15,"priceCurrency":"EUR","url":"https://x.example/e"}]`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			ev := model.Event{Title: "a", Date: "2026-12-20", URL: "https://x.example/e", Price: tt.price, SoldOut: tt.soldOut}

			// Act
			se := newStaticEvent(ev)
			ld := eventJSONLD(se, "")

			// Assert
			if se.PriceText != tt.wantText {
				t.Errorf("PriceText = %q, want %q", se.PriceText, tt.wantText)
			}
			got := ""
			if o, ok := ld["offers"]; ok {
				b, err := json.Marshal(o)
				if err != nil {
					t.Fatal(err)
				}
				got = string(b)
			}
			if got != tt.wantOffer {
				t.Errorf("offers = %s, want %s", got, tt.wantOffer)
			}
			if free := ld["isAccessibleForFree"] == true; free != tt.price.Free {
				t.Errorf("isAccessibleForFree = %v, want %v", free, tt.price.Free)
			}
		})
	}
}
