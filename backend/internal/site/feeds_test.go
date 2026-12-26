package site

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/settings"
)

//nolint:funlen,gocognit // accepted: over the size or complexity limit, split when next changed
func TestBuildCalendarFeeds(t *testing.T) {
	// Arrange
	webDir, _ := filepath.Abs(filepath.Join("..", "..", "..", "web"))
	root := t.TempDir()
	instDir := filepath.Join(root, "inst")
	day := func(n int) string { return testNow.AddDate(0, 0, n).Format("2006-01-02") }
	ev := func(id, title, cat, date, start, place string) string {
		return `{"id":"` + id + `","title":"` + title + `","category":"` + cat + `","date":"` + date + `","startTime":"` + start +
			`","location":{"name":"` + place + `"},"price":{"free":true,"amount":null}}`
	}
	writeFile(t, filepath.Join(instDir, "instance.json"), `{"name":"Testkiez","baseUrl":"https://musterstadt.test/"}`)
	writeFile(t, filepath.Join(instDir, "data", "events.json"), `{"generatedAt":"2026-12-14T05:00:00Z","events":[`+strings.Join([]string{
		ev("film-1", "Film", "Kino", day(1), "20:00", "Hof"),
		ev("markt-1", "Markt", "Natur & Umwelt", day(2), "", "Platz"),
		ev("farm-1", "Farm offen", "Natur & Umwelt", day(1), "09:00", "Farm"),
		ev("farm-2", "Farm offen", "Natur & Umwelt", day(2), "09:00", "Farm"),
		ev("farm-3", "Farm offen", "Natur & Umwelt", day(3), "09:00", "Farm"),
		ev("alt-1", "Vorbei", "Kino", "2000-01-01", "", "Hof"),
		ev("../boese", "Böse", "Kino", day(1), "", "Hof"),
	}, ",")+`]}`)
	writeFile(t, filepath.Join(instDir, "data", "categories.json"), `{"categories":[
	  {"name":"Kultur","icon":["M0 0"]},{"name":"Kino","icon":["M0 0"],"group":"Kultur"},
	  {"name":"Natur & Umwelt","icon":["M0 0"]},{"name":"Sport","icon":["M0 0"]}]}`)
	writeFile(t, filepath.Join(instDir, "places.json"), `{"types":[{"name":"Kultur","icon":["M0 0"]}],
	  "places":[{"id":"hof","name":"Hof","type":"Kultur","match":["Hof"]},{"id":"leer","name":"Leer","type":"Kultur","match":["nirgends"]}]}`)
	inst, err := instance.Load(instDir)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "out")

	// Act
	err = Build(t.Context(), inst, webDir, out, settings.SiteOptions{}, fixedNow, nil)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	all := readFile(t, filepath.Join(out, "feeds", "all.ics"))
	for _, want := range []string{"X-WR-CALNAME:Testkiez", "UID:film-1@musterstadt.test", "DTSTAMP:20261214T050000Z",
		"RRULE:FREQ=DAILY;COUNT=3", "BEGIN:VTIMEZONE", "TZID:Europe/Berlin"} {
		if !strings.Contains(all, want) {
			t.Errorf("all.ics lacks %q", want)
		}
	}
	if strings.Contains(all, "Vorbei") || strings.Contains(all, "farm-2@") {
		t.Error("all.ics has a past event or a single day of a series")
	}

	kultur := readFile(t, filepath.Join(out, "feeds", "category", "kultur.ics"))
	if !strings.Contains(kultur, "UID:film-1@") || strings.Contains(kultur, "Markt") {
		t.Errorf("group feed must hold its members only:\n%s", kultur)
	}
	if natur := readFile(t, filepath.Join(out, "feeds", "category", "natur-umwelt.ics")); !strings.Contains(natur, "SUMMARY:Markt") {
		t.Error("natur-umwelt.ics lacks Markt")
	}
	if sport := readFile(t, filepath.Join(out, "feeds", "category", "sport.ics")); strings.Contains(sport, "BEGIN:VEVENT") {
		t.Error("an empty category still gets a feed, without events")
	}

	if hof := readFile(t, filepath.Join(out, "feeds", "place", "hof.ics")); !strings.Contains(hof, "X-WR-CALNAME:Testkiez – Hof") || !strings.Contains(hof, "UID:film-1@") || strings.Contains(hof, "Markt") {
		t.Errorf("hof.ics:\n%s", hof)
	}
	if _, err := os.Stat(filepath.Join(out, "feeds", "place", "leer.ics")); err != nil {
		t.Error("a place without events still gets a feed")
	}

	// Calendars that subscribed before the English names go on.
	for former, now := range map[string]string{
		"alle.ics": "all.ics", "kategorie/kultur.ics": "category/kultur.ics", "ort/hof.ics": "place/hof.ics", "termin/farm-2.ics": "event/farm-2.ics",
	} {
		if readFile(t, filepath.Join(out, "kalender", former)) != readFile(t, filepath.Join(out, "feeds", now)) {
			t.Errorf("kalender/%s differs from feeds/%s", former, now)
		}
	}

	single := readFile(t, filepath.Join(out, "feeds", "event", "farm-2.ics"))
	if !strings.Contains(single, "UID:farm-2@musterstadt.test") || strings.Contains(single, "RRULE") || strings.Contains(single, "X-WR-CALNAME") {
		t.Errorf("single event file:\n%s", single)
	}
	if _, err := os.Stat(filepath.Join(out, "feeds", "event", "alt-1.ics")); err == nil {
		t.Error("past event got a file")
	}
	entries, _ := os.ReadDir(filepath.Join(out, "feeds", "event"))
	for _, e := range entries {
		if strings.Contains(e.Name(), "boese") {
			t.Error("invalid id got a file")
		}
	}

	var site struct {
		Feeds feedIndex `json:"feeds"`
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(out, "data", "site.json"))), &site); err != nil {
		t.Fatal(err)
	}
	want := feedIndex{All: "feeds/all.ics", Places: "feeds/place/", Events: "feeds/event/"}
	if site.Feeds.All != want.All || site.Feeds.Places != want.Places || site.Feeds.Events != want.Events ||
		site.Feeds.Categories["Natur & Umwelt"] != "feeds/category/natur-umwelt.ics" || len(site.Feeds.Categories) != 4 {
		t.Errorf("site.json feeds = %+v", site.Feeds)
	}
}

func TestBuildWithoutEventsHasNoFeeds(t *testing.T) {
	webDir, _ := filepath.Abs(filepath.Join("..", "..", "..", "web"))
	root := t.TempDir()
	instDir := filepath.Join(root, "inst")
	writeFile(t, filepath.Join(instDir, "instance.json"), `{"name":"Leer"}`)
	inst, err := instance.Load(instDir)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "out")

	if err := Build(t.Context(), inst, webDir, out, settings.SiteOptions{}, fixedNow, nil); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(out, "feeds")); err == nil {
		t.Error("feeds/ without events.json")
	}
	if strings.Contains(readFile(t, filepath.Join(out, "data", "site.json")), `"feeds"`) {
		t.Error("site.json lists feeds without events")
	}
}

func TestCategorySlug(t *testing.T) {
	used := map[string]bool{}
	for in, want := range map[string]string{"Natur & Umwelt": "natur-umwelt", "Bühne": "buehne", "!!!": ""} {
		if got := uniqueSlug(categorySlug(in), used); got != want {
			t.Errorf("slug(%q) = %q, want %q", in, got, want)
		}
	}
	if got := uniqueSlug("natur-umwelt", used); got != "natur-umwelt-2" {
		t.Errorf("duplicate slug = %q", got)
	}
}

func TestFeedHost(t *testing.T) {
	if got := feedHost("https://termine.musterstadt.test/"); got != "termine.musterstadt.test" {
		t.Errorf("feedHost = %q", got)
	}
	if got := feedHost(""); got != "openlitfass" {
		t.Errorf("feedHost without baseUrl = %q", got)
	}
}
