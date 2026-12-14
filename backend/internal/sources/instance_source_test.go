package sources

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"openlitfass/backend/internal/config"
)

func TestParseInstanceEventsTakesOverOwnEventsOnly(t *testing.T) {
	// Arrange: one event of the other instance's own sources, one it
	// took over from a third instance.
	body := `{"format":1,"events":[
	  {"id":"lesung-1a2b3c4d","title":"Lesung","date":"2030-05-01","startTime":"19:00","endTime":"21:00",
	   "category":"Literatur","categories":["Bildung","Literatur"],"location":{"name":"Bibliothek","address":"Musterweg 1, 13086 Berlin"},
	   "price":{"free":true,"amount":null},"source":"bib","sources":["bib","vhs"],"aliases":["lesung-alt"],"place":"bib:1","placeId":"bibliothek",
	   "familyFriendly":true,"cancelled":true},
	  {"id":"fremd-9f8e7d6c","title":"Fremd","date":"2030-05-02","startTime":"10:00","price":{"free":true},"imported":true}
	]}`
	cfg := config.SourceConfig{Name: "nachbar", URL: "https://nachbar.example"}

	// Act
	got, err := parseInstanceEvents([]byte(body), cfg, remoteSite{BaseURL: "https://nachbar.example/"})

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("want 1 event (imported one skipped), got %d: %+v", len(got), got)
	}
	e := got[0]
	checks := map[string][2]string{
		"title":      {e.Title, "Lesung"},
		"source":     {e.Source.Name, "nachbar"},
		"sourceId":   {e.Source.SourceID, "lesung-1a2b3c4d"},
		"id":         {e.ID, ""},
		"sourceName": {e.SourceName, ""},
		"place":      {e.Place, ""},
		"placeId":    {e.PlaceID, ""},
		"url":        {e.URL, "https://nachbar.example/#lesung-1a2b3c4d"},
		"categories": {strings.Join(e.Categories, ","), "Literatur,Bildung"},
		"address":    {e.Location.Address, "Musterweg 1, 13086 Berlin"},
	}
	for name, c := range checks {
		if c[0] != c[1] {
			t.Errorf("%s = %q, want %q", name, c[0], c[1])
		}
	}
	if e.Sources != nil || e.Aliases != nil || !e.Imported || !e.FamilyFriendly || !e.Cancelled || !e.Price.Free {
		t.Errorf("flags not taken over as expected: %+v", e)
	}
}

func TestParseInstanceEventsKeepsMainCategoryThroughFilters(t *testing.T) {
	// Arrange
	body := `{"events":[{"id":"a","title":"A","date":"2099-01-01","category":"Literatur","categories":["Bildung","Literatur"]}]}`
	cfg := config.SourceConfig{Name: "nachbar"}

	// Act
	got, err := parseInstanceEvents([]byte(body), cfg, remoteSite{BaseURL: "https://n.example"})
	got = applyCommonFilters(got, cfg)

	// Assert
	if err != nil || len(got) != 1 || got[0].Category != "Literatur" {
		t.Fatalf("got %+v, %v; want main category Literatur", got, err)
	}
}

func TestParseInstanceEventsKeepsOwnLink(t *testing.T) {
	// Arrange
	body := `{"events":[{"id":"a","title":"A","date":"2030-01-01","url":"https://venue.example/a"}]}`

	// Act
	got, err := parseInstanceEvents([]byte(body), config.SourceConfig{Name: "n"}, remoteSite{BaseURL: "https://n.example"})

	// Assert
	if err != nil || len(got) != 1 || got[0].URL != "https://venue.example/a" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestParseInstanceEventsRefusesNewerFormat(t *testing.T) {
	// Arrange
	body := fmt.Sprintf(`{"format":%d,"events":[]}`, EventsFormat+1)

	// Act
	_, err := parseInstanceEvents([]byte(body), config.SourceConfig{Name: "n"}, remoteSite{})

	// Assert
	if err == nil || !strings.Contains(err.Error(), "newer") {
		t.Fatalf("want a format error, got %v", err)
	}
}

func TestParseInstanceEventsRefusesOtherJSON(t *testing.T) {
	// Act
	_, err := parseInstanceEvents([]byte(`[1,2,3]`), config.SourceConfig{Name: "n"}, remoteSite{})

	// Assert
	if err == nil {
		t.Fatal("want an error for JSON that is not an events.json")
	}
}

func TestParseInstanceEventsConvertsTimezone(t *testing.T) {
	// Arrange: the other instance runs in London, this one in Berlin (UTC+1
	// in January); the late event moves to the next day.
	body := `{"events":[
	  {"id":"a","title":"A","date":"2030-01-10","startTime":"23:30","endTime":"23:45"},
	  {"id":"b","title":"B","date":"2030-01-10"}
	]}`

	// Act
	got, err := parseInstanceEvents([]byte(body), config.SourceConfig{Name: "n"}, remoteSite{Timezone: "Europe/London"})

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Date != "2030-01-11" || got[0].StartTime != "00:30" || got[0].EndTime != "00:45" {
		t.Errorf("timed event = %s %s-%s, want 2030-01-11 00:30-00:45", got[0].Date, got[0].StartTime, got[0].EndTime)
	}
	if got[1].Date != "2030-01-10" || got[1].StartTime != "" {
		t.Errorf("all-day event = %s %q, want date unchanged", got[1].Date, got[1].StartTime)
	}
}

func TestParseInstanceEventsRefusesUnknownTimezone(t *testing.T) {
	// Act
	_, err := parseInstanceEvents([]byte(`{"events":[]}`), config.SourceConfig{Name: "n"}, remoteSite{Timezone: "Mars/Olympus"})

	// Assert
	if err == nil {
		t.Fatal("want an error for an unknown timezone")
	}
}

func TestInstanceBase(t *testing.T) {
	cases := map[string]string{
		"https://weissens.ee":                          "https://weissens.ee/",
		"https://weissens.ee/":                         "https://weissens.ee/",
		"https://user.github.io/kiez":                  "https://user.github.io/kiez/",
		"https://weissens.ee/data/events.json":         "https://weissens.ee/",
		"https://weissens.ee/?x=1#termin":              "https://weissens.ee/",
		"https://user.github.io/kiez/data/events.json": "https://user.github.io/kiez/",
	}
	for in, want := range cases {
		got, err := instanceBase(in)
		if err != nil || got != want {
			t.Errorf("instanceBase(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "weissens.ee", "ftp://weissens.ee", "https://"} {
		if _, err := instanceBase(bad); err == nil {
			t.Errorf("instanceBase(%q) should fail", bad)
		}
	}
}

func TestInstanceSourceFetch(t *testing.T) {
	// Arrange: an instance under a sub path, with site.json.
	future := time.Now().AddDate(0, 0, 2).Format("2006-01-02")
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/kiez/data/events.json":
			fmt.Fprintf(w, `{"format":1,"events":[{"id":"x-1","title":"X","date":%q,"startTime":"18:00","price":{"free":true}}]}`, future)
		case "/kiez/data/site.json":
			fmt.Fprint(w, `{"name":"Kiez","baseUrl":"https://kiez.example","timezone":"Europe/Berlin"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	src := NewInstanceSource(config.SourceConfig{Name: "kiez", Type: "openlitfass", URL: srv.URL + "/kiez"})

	// Act
	got, err := src.Fetch(context.Background())

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Title != "X" || got[0].URL != "https://kiez.example/#x-1" || !got[0].Imported {
		t.Fatalf("got %+v", got)
	}
	joined := strings.Join(paths, " ")
	if !strings.Contains(joined, "/robots.txt") {
		t.Errorf("robots.txt was not checked: %v", paths)
	}
}

func TestInstanceSourceWorksWithoutSiteJSON(t *testing.T) {
	// Arrange
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/data/events.json" {
			fmt.Fprint(w, `{"events":[{"id":"x-1","title":"X","date":"2030-01-01"}]}`)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	src := NewInstanceSource(config.SourceConfig{Name: "kiez", URL: srv.URL})

	// Act
	got, err := src.Fetch(context.Background())

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].URL != srv.URL+"/#x-1" {
		t.Fatalf("got %+v", got)
	}
}

func TestInstanceSourceFailsWithoutEventsJSON(t *testing.T) {
	// Arrange
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	src := NewInstanceSource(config.SourceConfig{Name: "kiez", URL: srv.URL})

	// Act
	_, err := src.Fetch(context.Background())

	// Assert
	if err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("want a 404 error, got %v", err)
	}
}

func TestInstanceSourceIsRegistered(t *testing.T) {
	if _, ok := newTypedSource(config.SourceConfig{Type: "openlitfass"}).(*InstanceSource); !ok {
		t.Fatal(`type "openlitfass" is not wired up in newTypedSource`)
	}
}
