package site

import (
	"encoding/json"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/settings"
)

// embedInstance writes an instance with events today+1, today+90 (beyond
// the embed window) and one in the past, a place and categories.
func embedInstance(t *testing.T) (instance.Instance, string, string) {
	t.Helper()
	webDir, err := filepath.Abs(filepath.Join("..", "..", "..", "web"))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	instDir := filepath.Join(root, "inst")
	day := func(n int) string { return testNow.AddDate(0, 0, n).Format("2006-01-02") }
	writeFile(t, filepath.Join(instDir, "instance.json"), `{"name":"Testkiez","language":"de","baseUrl":"https://musterstadt.test"}`)
	writeFile(t, filepath.Join(instDir, "data", "events.json"), `{"events":[
	  {"id":"film-1","title":"Film <am> Hof","category":"Kino","date":"`+day(1)+`","startTime":"20:00","location":{"name":"KINO Hof"},"price":{"free":true,"amount":null},"cancelled":true},
	  {"id":"markt-1","title":"Markt","category":"Markt","date":"`+day(1)+`","location":{"name":"Platz"},"price":{"free":false,"amount":null}},
	  {"id":"spaeter-1","title":"Später","date":"`+day(90)+`","location":{"name":""},"price":{"free":false,"amount":null}},
	  {"id":"alt-1","title":"Vorbei","date":"2000-01-01","location":{"name":""},"price":{"free":false,"amount":null}}]}`)
	writeFile(t, filepath.Join(instDir, "data", "categories.json"), `{"categories":[
	  {"name":"Kultur","icon":["M1 1"]},{"name":"Kino","icon":["M2 2"],"group":"Kultur"}]}`)
	writeFile(t, filepath.Join(instDir, "places.json"), `{
	  "types":[{"name":"Kultur","icon":["M0 0"]}],
	  "places":[{"id":"hof","name":"Hof","type":"Kultur","address":"Weg 1, 99999 Musterstadt"}]}`)
	writeFile(t, filepath.Join(instDir, "site", CustomScriptFile), `// statistics`)
	inst, err := instance.Load(instDir)
	if err != nil {
		t.Fatal(err)
	}
	return inst, webDir, filepath.Join(root, "out")
}

func TestBuildEmbed(t *testing.T) {
	// Arrange
	inst, webDir, out := embedInstance(t)

	// Act
	err := Build(t.Context(), inst, webDir, out, settings.SiteOptions{Embed: true}, fixedNow, nil)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	page := plainNames(readFile(t, filepath.Join(out, EmbedFile)))
	for _, want := range []string{
		`<title>Termine – Testkiez</title>`,
		`<meta name="robots" content="noindex">`,
		`<base target="_blank">`,
		`<script type="module" src="js/embed.bundle.js"></script>`,
		`<main class="embed" data-timezone="Europe/Berlin" data-later="` + testNow.AddDate(0, 0, 90).Format("2006-01-02") + `"`,
		`Film &lt;am&gt; Hof`,
		`data-category="Kino|Kultur" data-place="hof" data-place-name="KINO Hof"`,
		`data-category="Markt" data-place="" data-place-name="Platz"`,
		`href="events/#film-1" rel="noopener"`,
		`<symbol id="i0" viewBox="0 0 24 24"><path d="M2 2"/></symbol>`,
		`<use href="#i0"/>`,
		`event-card--cancelled`,
		`Alle Termine bei Testkiez`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("embed.html lacks %q", want)
		}
	}
	for _, unwanted := range []string{"spaeter-1", "alt-1", CustomScriptFile, "localStorage", "manifest", "sw.js"} {
		if strings.Contains(page, unwanted) {
			t.Errorf("embed.html contains %q", unwanted)
		}
	}
	for _, f := range []string{"js/embed.js", "js/lib/embed.js", "css/embed.css"} {
		if _, err := os.Stat(filepath.Join(out, f)); err != nil {
			t.Errorf("%s missing: %v", f, err)
		}
	}
	if _, err := os.Stat(filepath.Join(out, "events", "film-1.html")); err == nil {
		t.Error("embed alone must not write the pages of the events")
	}
}

func TestBuildEmbedOffByDefault(t *testing.T) {
	// Arrange
	inst, webDir, out := embedInstance(t)

	// Act
	err := Build(t.Context(), inst, webDir, out, settings.SiteOptions{}, fixedNow, nil)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, EmbedFile)); err == nil {
		t.Errorf("%s should not exist by default", EmbedFile)
	}
}

func TestBuildEmbedWithSitemapListsNoEventPages(t *testing.T) {
	// Arrange
	inst, webDir, out := embedInstance(t)

	// Act
	err := Build(t.Context(), inst, webDir, out, settings.SiteOptions{Embed: true, Sitemap: true}, fixedNow, nil)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if sm := readFile(t, filepath.Join(out, "sitemap.xml")); strings.Contains(sm, "film-1") {
		t.Errorf("sitemap lists static pages that were not built:\n%s", sm)
	}
}

func TestBuildEmbedCapsEvents(t *testing.T) {
	// Arrange
	inst, webDir, out := embedInstance(t)
	tomorrow := testNow.AddDate(0, 0, 1).Format("2006-01-02")
	dayAfter := testNow.AddDate(0, 0, 2).Format("2006-01-02")
	var b strings.Builder
	b.WriteString(`{"events":[`)
	for i := 0; i < maxEmbedEvents+3; i++ {
		b.WriteString(`{"id":"e-` + strconv.Itoa(i) + `","title":"T","date":"` + tomorrow + `","location":{"name":""},"price":{"free":false,"amount":null}},`)
	}
	b.WriteString(`{"id":"next-day","title":"T","date":"` + dayAfter + `","location":{"name":""},"price":{"free":false,"amount":null}}]}`)
	writeFile(t, inst.EventsOutput(), b.String())

	// Act
	err := Build(t.Context(), inst, webDir, out, settings.SiteOptions{Embed: true}, fixedNow, nil)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	page, later := readFile(t, filepath.Join(out, EmbedFile)), readFile(t, filepath.Join(out, embedLaterFile))
	if n := strings.Count(page, `<li data-category=`); n != maxEmbedEvents+3 {
		t.Errorf("embed.html lists %d events, want the whole day with %d", n, maxEmbedEvents+3)
	}
	if n := strings.Count(later, `<li data-category=`); n != 1 || !strings.Contains(later, "#next-day") {
		t.Errorf("%s lists %d events, want the one of the next day", embedLaterFile, n)
	}
}

func TestBuildEmbedLaterDays(t *testing.T) {
	// Arrange
	inst, webDir, out := embedInstance(t)

	// Act
	err := Build(t.Context(), inst, webDir, out, settings.SiteOptions{Embed: true}, fixedNow, nil)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	later := readFile(t, filepath.Join(out, embedLaterFile))
	if !strings.Contains(later, `href="events/#spaeter-1"`) || strings.Contains(later, "#film-1") {
		t.Errorf("%s must hold the days after the embed window only", embedLaterFile)
	}
	for _, unwanted := range []string{"data-later", CustomScriptFile} {
		if strings.Contains(later, unwanted) {
			t.Errorf("%s contains %q", embedLaterFile, unwanted)
		}
	}
}

func TestBuildEmbedSubscribeLink(t *testing.T) {
	// Arrange
	inst, webDir, out := embedInstance(t)

	// Act
	err := Build(t.Context(), inst, webDir, out, settings.SiteOptions{Embed: true}, fixedNow, nil)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	page := plainNames(readFile(t, filepath.Join(out, EmbedFile)))
	m := regexp.MustCompile(`<a class="embed-subscribe" id="embedSubscribe" href="([^"]*)" data-categories="([^"]*)" data-places="([^"]*)" data-filtered-label="Diese Termine abonnieren">Alle Termine abonnieren</a>`).FindStringSubmatch(page)
	if m == nil {
		t.Fatalf("embed.html lacks the subscribe link")
	}
	if m[1] != FeedsDir+"/all.ics" || m[3] != FeedsDir+"/place/" {
		t.Errorf("subscribe link: href %q, data-places %q", m[1], m[3])
	}
	var cats map[string]string
	if err := json.Unmarshal([]byte(html.UnescapeString(m[2])), &cats); err != nil {
		t.Fatalf("data-categories %q: %v", m[2], err)
	}
	if cats["kino"] != FeedsDir+"/category/kino.ics" || cats["kultur"] != FeedsDir+"/category/kultur.ics" {
		t.Errorf("data-categories = %v", cats)
	}
	for _, rel := range []string{m[1], cats["kino"], m[3] + "hof.ics"} {
		if _, err := os.Stat(filepath.Join(out, filepath.FromSlash(rel))); err != nil {
			t.Errorf("feed %s missing: %v", rel, err)
		}
	}
}

func TestBuildEmbedWithoutFeedsHasNoSubscribeLink(t *testing.T) {
	// Arrange
	inst, webDir, out := embedInstance(t)
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}

	// Act
	b := &builder{inst: inst, webDir: webDir, out: out, clk: model.FixedClock(testLoc, testNow), texts: german, l: logging.OrDiscard(nil)}
	err := b.embed(nil, nil)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if page := plainNames(readFile(t, filepath.Join(out, EmbedFile))); strings.Contains(page, "embedSubscribe") {
		t.Errorf("embed.html offers a subscribe link without feeds")
	}
}

// embed.js computes "today" in the zone the page carries.
func TestBuildEmbedInstanceTimezone(t *testing.T) {
	// Arrange
	inst, webDir, out := embedInstance(t)
	writeFile(t, filepath.Join(inst.Dir, "instance.json"), `{"name":"Testkiez","timezone":"America/New_York"}`)
	inst, err := instance.Load(inst.Dir)
	if err != nil {
		t.Fatal(err)
	}

	// Act
	err = Build(t.Context(), inst, webDir, out, settings.SiteOptions{Embed: true}, fixedNow, nil)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if page := plainNames(readFile(t, filepath.Join(out, EmbedFile))); !strings.Contains(page, `data-timezone="America/New_York"`) {
		t.Errorf("embed.html lacks the instance time zone:\n%s", page)
	}
}
