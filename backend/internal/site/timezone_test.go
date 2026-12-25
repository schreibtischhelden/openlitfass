package site

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/settings"
)

// An instance outside Berlin gets "today" and the feeds' time zone from its
// own "timezone", without a fetch in the same process: build-site run on
// its own.
//
//nolint:gocognit // accepted: over the size or complexity limit, split when next changed
func TestBuildUsesInstanceTimezoneAroundMidnight(t *testing.T) {
	webDir, _ := filepath.Abs(filepath.Join("..", "..", "..", "web"))
	ev := func(id, title, date, start string) string {
		return `{"id":"` + id + `","title":"` + title + `","category":"Kino","date":"` + date + `","startTime":"` + start +
			`","location":{"name":"Hof"},"price":{"free":true,"amount":null}}`
	}
	// 04:30 UTC is 23:30 on 21 December in New York, but already
	// 22 December in Berlin; 05:30 UTC is 00:30 on 22 December in New York.
	for name, tt := range map[string]struct {
		now          time.Time
		today        string
		lateKept     bool
		startHeading string
	}{
		"before midnight": {time.Date(2026, 12, 22, 4, 30, 0, 0, time.UTC), "2026-12-21", true, "Spätfilm"},
		"after midnight":  {time.Date(2026, 12, 22, 5, 30, 0, 0, time.UTC), "2026-12-22", false, "Frühstück"},
	} {
		t.Run(name, func(t *testing.T) {
			// Arrange
			root := t.TempDir()
			instDir := filepath.Join(root, "inst")
			writeFile(t, filepath.Join(instDir, "instance.json"), `{"name":"Testkiez","language":"de","baseUrl":"https://musterstadt.test/","timezone":"America/New_York"}`)
			writeFile(t, filepath.Join(instDir, "data", "events.json"), `{"generatedAt":"2026-12-21T05:00:00Z","events":[`+
				ev("spaet-1", "Spätfilm", "2026-12-21", "23:45")+","+ev("frueh-1", "Frühstück", "2026-12-22", "09:00")+`]}`)
			writeFile(t, filepath.Join(instDir, "data", "categories.json"), `{"categories":[{"name":"Kino","icon":["M0 0"]}]}`)
			inst, err := instance.Load(instDir)
			if err != nil {
				t.Fatal(err)
			}
			out := filepath.Join(root, "out")
			now := func() time.Time { return tt.now }

			// Act
			err = Build(t.Context(), inst, webDir, out, settings.SiteOptions{StaticPages: true, Sitemap: true}, now, nil)

			// Assert
			if err != nil {
				t.Fatal(err)
			}
			feed := readFile(t, filepath.Join(out, "kalender", "alle.ics"))
			for _, want := range []string{"X-WR-TIMEZONE:America/New_York", "BEGIN:VTIMEZONE", "TZID:America/New_York",
				"DTSTART;TZID=America/New_York:20261222T090000"} {
				if !strings.Contains(feed, want) {
					t.Errorf("alle.ics lacks %q:\n%s", want, feed)
				}
			}
			if strings.Contains(feed, "Europe/Berlin") {
				t.Errorf("alle.ics uses Berlin:\n%s", feed)
			}
			if got := strings.Contains(feed, "UID:spaet-1@"); got != tt.lateKept {
				t.Errorf("alle.ics has the event of 21 December = %v, want %v", got, tt.lateKept)
			}
			if got := strings.Contains(readFile(t, filepath.Join(out, StaticDir, "index.html")), "Spätfilm"); got != tt.lateKept {
				t.Errorf("events/ lists the event of 21 December = %v, want %v", got, tt.lateKept)
			}
			index := readFile(t, filepath.Join(out, "index.html"))
			if !strings.Contains(index, "Heute · ") || !strings.Contains(index, tt.startHeading) {
				t.Errorf("start page should show today with %q", tt.startHeading)
			}
			if sitemap := readFile(t, filepath.Join(out, "sitemap.xml")); !strings.Contains(sitemap, "<lastmod>"+tt.today+"</lastmod>") {
				t.Errorf("sitemap.xml lastmod is not %s:\n%s", tt.today, sitemap)
			}
		})
	}
}
