package site

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/settings"
)

// The page directories of the tests, which build in the default language.
const (
	enEvents = "events"
	enPlaces = "places"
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

//nolint:funlen,gocognit // accepted: over the size or complexity limit, split when next changed
func TestBuildStaticPages(t *testing.T) {
	webDir, err := filepath.Abs(filepath.Join("..", "..", "..", "web"))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	instDir := filepath.Join(root, "inst")
	tomorrow := testNow.AddDate(0, 0, 1).Format("2006-01-02")
	writeFile(t, filepath.Join(instDir, "instance.json"),
		`{"name":"Testkiez","baseUrl":"https://musterstadt.test/","imprintUrl":"impressum.html"}`)
	writeFile(t, filepath.Join(instDir, "data", "events.json"), `{"events":[
	  {"id":"lesung-abc123","title":"Lesung <im> Hof","description":"Mehr: https://musterstadt.test/x","category":"Kultur",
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
	if err := Build(t.Context(), inst, webDir, out, settings.SiteOptions{StaticPages: true, Sitemap: true}, fixedNow, nil); err != nil {
		t.Fatal(err)
	}

	page := readFile(t, filepath.Join(out, enEvents, "lesung-abc123.html"))
	for _, want := range []string{
		"Lesung &lt;im&gt; Hof",
		`<link rel="canonical" href="https://musterstadt.test/events/lesung-abc123.html">`,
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
	plain := readFile(t, filepath.Join(out, enEvents, "ohne-bild.html"))
	if strings.Contains(plain, "og:image") || !strings.Contains(plain, `<meta name="twitter:card" content="summary">`) {
		t.Error("event page without image must stay at twitter:card summary without og:image")
	}

	list := readFile(t, filepath.Join(out, enEvents, "index.html"))
	if !strings.Contains(list, `href="../events/lesung-abc123.html"`) || strings.Contains(list, "Vorbei") || strings.Contains(list, "Böse") {
		t.Errorf("list page has wrong events:\n%s", list)
	}
	for _, name := range []string{"alt-1.html", "boese.html"} {
		if _, err := os.Stat(filepath.Join(out, enEvents, name)); err == nil {
			t.Errorf("%s should not exist", name)
		}
	}
	if _, err := os.Stat(filepath.Join(out, "templates")); err == nil {
		t.Error("templates/ must not be copied to the output")
	}
	if _, err := os.Stat(filepath.Join(out, "js", "lib", "distance.test.js")); err == nil {
		t.Error("front-end tests must not be copied to the output")
	}
	for _, js := range []string{"main.js", "lib/distance.js"} {
		if _, err := os.Stat(filepath.Join(out, "js", filepath.FromSlash(js))); err != nil {
			t.Errorf("js/%s missing from the output: %v", js, err)
		}
	}

	sm := readFile(t, filepath.Join(out, "sitemap.xml"))
	if !strings.Contains(sm, "<loc>https://musterstadt.test/events/lesung-abc123.html</loc>") || !strings.Contains(sm, "<loc>https://musterstadt.test/</loc>") {
		t.Errorf("sitemap:\n%s", sm)
	}
	// Plain sitemap: no stylesheet, so browsers show their XML tree view.
	if strings.Contains(sm, "xml-stylesheet") || strings.Contains(sm, "urn:openlitfass") {
		t.Errorf("sitemap should be plain sitemaps.org XML:\n%s", sm)
	}
	if rb := readFile(t, filepath.Join(out, "robots.txt")); !strings.Contains(rb, "Sitemap: https://musterstadt.test/sitemap.xml") {
		t.Errorf("robots.txt:\n%s", rb)
	}
	idx := readFile(t, filepath.Join(out, "index.html"))
	if !strings.Contains(idx, `<link rel="canonical" href="https://musterstadt.test/">`) {
		t.Error("index.html lacks canonical link")
	}
	// No event today: the start page pre-renders the next day with events.
	if !strings.Contains(idx, `href="events/lesung-abc123.html"`) || !strings.Contains(idx, "Lesung &lt;im&gt; Hof") || strings.Contains(idx, "Heute ·") {
		t.Error("index.html lacks the pre-rendered next day")
	}
}

// Default (no OL_STATIC_PAGES / OL_SITEMAP_GENERATOR): no SEO extras.
func TestBuildDefaultsWithoutExtras(t *testing.T) {
	webDir, _ := filepath.Abs(filepath.Join("..", "..", "..", "web"))
	root := t.TempDir()
	instDir := filepath.Join(root, "inst")
	tomorrow := testNow.AddDate(0, 0, 1).Format("2006-01-02")
	writeFile(t, filepath.Join(instDir, "instance.json"), `{"name":"Schlicht","baseUrl":"https://musterstadt.test"}`)
	writeFile(t, filepath.Join(instDir, "data", "events.json"), `{"events":[
	  {"id":"lesung-abc123","title":"Lesung","date":"`+tomorrow+`","location":{"name":""},"price":{"free":true,"amount":null}}]}`)
	inst, err := instance.Load(instDir)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "out")
	if err := Build(t.Context(), inst, webDir, out, settings.SiteOptions{}, fixedNow, nil); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{enEvents, "sitemap.xml", "robots.txt"} {
		if _, err := os.Stat(filepath.Join(out, name)); err == nil {
			t.Errorf("%s should not exist by default", name)
		}
	}
	if idx := readFile(t, filepath.Join(out, "index.html")); strings.Contains(idx, "lesung-abc123") || strings.Contains(idx, enEvents+"/") {
		t.Error("index.html should not pre-render or link static pages by default")
	}
	if idx := readFile(t, filepath.Join(out, "index.html")); strings.Contains(idx, CustomScriptFile) {
		t.Errorf("index.html should not load %s without site/%s", CustomScriptFile, CustomScriptFile)
	}
}

func TestBuildCustomScript(t *testing.T) {
	// Arrange
	webDir, _ := filepath.Abs(filepath.Join("..", "..", "..", "web"))
	root := t.TempDir()
	instDir := filepath.Join(root, "inst")
	tomorrow := testNow.AddDate(0, 0, 1).Format("2006-01-02")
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
	if err := Build(t.Context(), inst, webDir, out, settings.SiteOptions{StaticPages: true}, fixedNow, nil); err != nil {
		t.Fatal(err)
	}

	// Assert
	if got := readFile(t, filepath.Join(out, CustomScriptFile)); got != `console.log("hi")` {
		t.Errorf("%s not copied: %q", CustomScriptFile, got)
	}
	for file, want := range map[string]string{
		"index.html":                                  `<script src="custom-script.js" defer></script>`,
		filepath.Join(enEvents, "index.html"):         `<script src="../custom-script.js" defer></script>`,
		filepath.Join(enEvents, "lesung-abc123.html"): `<script src="../custom-script.js" defer></script>`,
	} {
		if page := readFile(t, filepath.Join(out, file)); !strings.Contains(page, want) {
			t.Errorf("%s: missing %s", file, want)
		}
	}
}

func TestBuildWritesAliasPages(t *testing.T) {
	// Arrange
	webDir, err := filepath.Abs(filepath.Join("..", "..", "..", "web"))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	instDir := filepath.Join(root, "inst")
	tomorrow := testNow.AddDate(0, 0, 1).Format("2006-01-02")
	writeFile(t, filepath.Join(instDir, "instance.json"), `{"name":"Testkiez","baseUrl":"https://musterstadt.test"}`)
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
	if err := Build(t.Context(), inst, webDir, out, settings.SiteOptions{StaticPages: true, Sitemap: true}, fixedNow, nil); err != nil {
		t.Fatal(err)
	}

	// Assert
	page := readFile(t, filepath.Join(out, enEvents, "sweeney-todd-kaisersaal-spezial-5e6f7a8b.html"))
	for _, want := range []string{
		`<meta http-equiv="refresh" content="0; url=sweeney-todd-1a2b3c4d.html">`,
		`<link rel="canonical" href="https://musterstadt.test/events/sweeney-todd-1a2b3c4d.html">`,
		`<meta name="robots" content="noindex">`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("alias page lacks %q:\n%s", want, page)
		}
	}
	if list := readFile(t, filepath.Join(out, enEvents, "index.html")); strings.Contains(list, "refresh") {
		t.Error("an alias must not overwrite the list page")
	}
	if sm := readFile(t, filepath.Join(out, "sitemap.xml")); strings.Contains(sm, "kaisersaal") {
		t.Errorf("sitemap must list only the event's own page:\n%s", sm)
	}
}
