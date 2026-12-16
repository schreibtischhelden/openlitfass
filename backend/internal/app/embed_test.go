package app

import (
	"encoding/json"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/model"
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
	day := func(n int) string { return time.Now().In(model.Local).AddDate(0, 0, n).Format("2006-01-02") }
	writeFile(t, filepath.Join(instDir, "instance.json"), `{"name":"Testkiez","baseUrl":"https://example.org"}`)
	writeFile(t, filepath.Join(instDir, "data", "events.json"), `{"events":[
	  {"id":"film-1","title":"Film <am> Hof","category":"Kino","date":"`+day(1)+`","startTime":"20:00","location":{"name":"KINO Hof"},"price":{"free":true,"amount":null},"cancelled":true},
	  {"id":"markt-1","title":"Markt","category":"Markt","date":"`+day(1)+`","location":{"name":"Platz"},"price":{"free":false,"amount":null}},
	  {"id":"spaeter-1","title":"Später","date":"`+day(90)+`","location":{"name":""},"price":{"free":false,"amount":null}},
	  {"id":"alt-1","title":"Vorbei","date":"2000-01-01","location":{"name":""},"price":{"free":false,"amount":null}}]}`)
	writeFile(t, filepath.Join(instDir, "data", "categories.json"), `{"categories":[
	  {"name":"Kultur","icon":["M1 1"]},{"name":"Kino","icon":["M2 2"],"group":"Kultur"}]}`)
	writeFile(t, filepath.Join(instDir, "places.json"), `{
	  "types":[{"name":"Kultur","icon":["M0 0"]}],
	  "places":[{"id":"hof","name":"Hof","type":"Kultur","address":"Weg 1, 13086 Berlin"}]}`)
	writeFile(t, filepath.Join(instDir, "site", CustomScriptFile), `// statistics`)
	inst, err := instance.Load(instDir)
	if err != nil {
		t.Fatal(err)
	}
	return inst, webDir, filepath.Join(root, "out")
}

func TestBuildSiteEmbed(t *testing.T) {
	// Arrange
	inst, webDir, out := embedInstance(t)

	// Act
	err := BuildSite(inst, webDir, out, SiteOptions{Embed: true})

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	page := readFile(t, filepath.Join(out, EmbedFile))
	for _, want := range []string{
		`<title>Termine – Testkiez</title>`,
		`<meta name="robots" content="noindex">`,
		`<base target="_blank">`,
		`<script src="js/embed.js" defer></script>`,
		`Film &lt;am&gt; Hof`,
		`data-kategorie="Kino|Kultur" data-ort="hof" data-ortname="KINO Hof"`,
		`data-kategorie="Markt" data-ort="" data-ortname="Platz"`,
		`href="./#film-1" rel="noopener"`,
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
	for _, f := range []string{"js/embed.js", "css/embed.css"} {
		if _, err := os.Stat(filepath.Join(out, f)); err != nil {
			t.Errorf("%s missing: %v", f, err)
		}
	}
	if _, err := os.Stat(filepath.Join(out, StaticDir)); err == nil {
		t.Errorf("embed alone must not write %s/", StaticDir)
	}
}

func TestBuildSiteEmbedOffByDefault(t *testing.T) {
	// Arrange
	inst, webDir, out := embedInstance(t)

	// Act
	err := BuildSite(inst, webDir, out, SiteOptions{})

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, EmbedFile)); err == nil {
		t.Errorf("%s should not exist by default", EmbedFile)
	}
}

func TestBuildSiteEmbedWithSitemapListsNoEventPages(t *testing.T) {
	// Arrange
	inst, webDir, out := embedInstance(t)

	// Act
	err := BuildSite(inst, webDir, out, SiteOptions{Embed: true, Sitemap: true})

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if sm := readFile(t, filepath.Join(out, "sitemap.xml")); strings.Contains(sm, StaticDir+"/") {
		t.Errorf("sitemap lists static pages that were not built:\n%s", sm)
	}
}

func TestBuildSiteEmbedCapsEvents(t *testing.T) {
	// Arrange
	inst, webDir, out := embedInstance(t)
	tomorrow := time.Now().In(model.Local).AddDate(0, 0, 1).Format("2006-01-02")
	var b strings.Builder
	b.WriteString(`{"events":[`)
	for i := 0; i < maxEmbedEvents+3; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`{"id":"e-` + strconv.Itoa(i) + `","title":"T","date":"` + tomorrow + `","location":{"name":""},"price":{"free":false,"amount":null}}`)
	}
	b.WriteString(`]}`)
	writeFile(t, inst.EventsOutput(), b.String())

	// Act
	err := BuildSite(inst, webDir, out, SiteOptions{Embed: true})

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(readFile(t, filepath.Join(out, EmbedFile)), `<li data-kategorie=`); n != maxEmbedEvents {
		t.Errorf("embed.html lists %d events, want %d", n, maxEmbedEvents)
	}
}

func TestEmbedPageMayBeFramed(t *testing.T) {
	// Arrange
	inst, webDir, _ := embedInstance(t)
	s := &Server{Instance: inst, WebDir: webDir, PublicDir: inst.Path("public"), Options: SiteOptions{Embed: true}}
	if err := s.Rebuild(); err != nil {
		t.Fatal(err)
	}
	h := s.Handler()

	// Act
	embed := get(t, h, "/"+EmbedFile)
	index := get(t, h, "/")

	// Assert
	if csp := embed.Header.Get("Content-Security-Policy"); embed.StatusCode != 200 || !strings.HasSuffix(csp, "; frame-ancestors *") {
		t.Errorf("embed.html: %d, Content-Security-Policy %q", embed.StatusCode, csp)
	}
	if xfo := embed.Header.Get("X-Frame-Options"); xfo != "" {
		t.Errorf("embed.html X-Frame-Options = %q, want none", xfo)
	}
	if csp := index.Header.Get("Content-Security-Policy"); !strings.HasSuffix(csp, "; frame-ancestors 'self'") {
		t.Errorf("index Content-Security-Policy = %q, want frame-ancestors 'self'", csp)
	}
	if xfo := index.Header.Get("X-Frame-Options"); xfo != "SAMEORIGIN" {
		t.Errorf("index X-Frame-Options = %q, want SAMEORIGIN", xfo)
	}
	if pp := embed.Header.Get("Permissions-Policy"); !strings.Contains(pp, "geolocation=()") {
		t.Errorf("embed.html Permissions-Policy = %q, want geolocation blocked", pp)
	}
	if pp := index.Header.Get("Permissions-Policy"); !strings.Contains(pp, "geolocation=(self)") {
		t.Errorf("index Permissions-Policy = %q, want geolocation=(self)", pp)
	}
}

func TestResolveSettingsEmbed(t *testing.T) {
	tests := []struct {
		name       string
		flag       *bool
		env        string
		file       *bool
		want       bool
		wantSource string
	}{
		{"default", nil, "", nil, false, "default"},
		{"instance.json", nil, "", ptr(true), true, "instance.json embed"},
		{"environment overrides instance.json", nil, "false", ptr(true), false, EnvEmbed},
		{"flag overrides environment", ptr(true), "false", nil, true, "-embed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			clearSettingsEnv(t)
			captureLog(t)
			t.Setenv(EnvEmbed, tt.env)

			// Act
			got := ResolveSettings(instance.Config{Embed: tt.file}, Flags{Embed: tt.flag})

			// Assert
			if got.Embed.Value != tt.want || got.Embed.Source != tt.wantSource {
				t.Errorf("Embed = %t from %q, want %t from %q", got.Embed.Value, got.Embed.Source, tt.want, tt.wantSource)
			}
			if got.SiteOptions().Embed != tt.want {
				t.Errorf("SiteOptions().Embed = %t, want %t", got.SiteOptions().Embed, tt.want)
			}
		})
	}
}

func TestBuildSiteEmbedSubscribeLink(t *testing.T) {
	// Arrange
	inst, webDir, out := embedInstance(t)

	// Act
	err := BuildSite(inst, webDir, out, SiteOptions{Embed: true})

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	page := readFile(t, filepath.Join(out, EmbedFile))
	m := regexp.MustCompile(`<a class="embed-subscribe" id="embedSubscribe" href="([^"]*)" data-kategorien="([^"]*)" data-orte="([^"]*)">Alle Termine abonnieren</a>`).FindStringSubmatch(page)
	if m == nil {
		t.Fatalf("embed.html lacks the subscribe link")
	}
	if m[1] != FeedsDir+"/alle.ics" || m[3] != FeedsDir+"/ort/" {
		t.Errorf("subscribe link: href %q, data-orte %q", m[1], m[3])
	}
	var cats map[string]string
	if err := json.Unmarshal([]byte(html.UnescapeString(m[2])), &cats); err != nil {
		t.Fatalf("data-kategorien %q: %v", m[2], err)
	}
	if cats["kino"] != FeedsDir+"/kategorie/kino.ics" || cats["kultur"] != FeedsDir+"/kategorie/kultur.ics" {
		t.Errorf("data-kategorien = %v", cats)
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
	err := buildEmbed(inst, webDir, out, nil, nil)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if page := readFile(t, filepath.Join(out, EmbedFile)); strings.Contains(page, "embedSubscribe") {
		t.Errorf("embed.html offers a subscribe link without feeds")
	}
}
