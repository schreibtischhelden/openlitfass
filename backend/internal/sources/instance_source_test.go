package sources

import (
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
	   "category":"Literatur","categories":["Bildung","Literatur"],"location":{"name":"Bibliothek","address":"Musterstraße 1, 99999 Musterstadt"},
	   "price":{"free":true,"amount":null},"source":"bib","sources":["bib","vhs"],"aliases":["lesung-alt"],"place":"bib:1","placeId":"bibliothek",
	   "familyFriendly":true,"cancelled":true},
	  {"id":"fremd-9f8e7d6c","title":"Fremd","date":"2030-05-02","startTime":"10:00","price":{"free":true},"imported":true}
	]}`
	cfg := config.Source{Name: "nachbar", URL: "https://nachbar.example"}

	// Act
	got, err := parseInstanceEvents([]byte(body), cfg, remoteSite{BaseURL: "https://nachbar.example/"}, Run{Clock: testClock})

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
		"address":    {e.Location.Address, "Musterstraße 1, 99999 Musterstadt"},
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
	t.Parallel()
	// Arrange
	body := `{"events":[{"id":"a","title":"A","date":"2099-01-01","category":"Literatur","categories":["Bildung","Literatur"]}]}`
	cfg := config.Source{Name: "nachbar"}

	// Act
	got, err := parseInstanceEvents([]byte(body), cfg, remoteSite{BaseURL: "https://n.example"}, Run{Clock: testClock})
	got = applyCommonFilters(got, cfg)

	// Assert
	if err != nil || len(got) != 1 || got[0].Category != "Literatur" {
		t.Fatalf("got %+v, %v; want main category Literatur", got, err)
	}
}

func TestParseInstanceEventsKeepsOwnLink(t *testing.T) {
	t.Parallel()
	// Arrange
	body := `{"events":[{"id":"a","title":"A","date":"2030-01-01","url":"https://venue.example/a"}]}`

	// Act
	got, err := parseInstanceEvents([]byte(body), config.Source{Name: "n"}, remoteSite{BaseURL: "https://n.example"}, Run{Clock: testClock})

	// Assert
	if err != nil || len(got) != 1 || got[0].URL != "https://venue.example/a" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestParseInstanceEventsRefusesNewerFormat(t *testing.T) {
	t.Parallel()
	// Arrange
	body := fmt.Sprintf(`{"format":%d,"events":[]}`, EventsFormat+1)

	// Act
	_, err := parseInstanceEvents([]byte(body), config.Source{Name: "n"}, remoteSite{}, Run{Clock: testClock})

	// Assert
	if err == nil || !strings.Contains(err.Error(), "newer") {
		t.Fatalf("want a format error, got %v", err)
	}
}

func TestParseInstanceEventsRefusesOtherJSON(t *testing.T) {
	t.Parallel()
	// Act
	_, err := parseInstanceEvents([]byte(`[1,2,3]`), config.Source{Name: "n"}, remoteSite{}, Run{Clock: testClock})

	// Assert
	if err == nil {
		t.Fatal("want an error for JSON that is not an events.json")
	}
}

func TestParseInstanceEventsConvertsTimezone(t *testing.T) {
	t.Parallel()
	// Arrange: the other instance runs in London, this one in Berlin (UTC+1
	// in January); the late event moves to the next day.
	body := `{"events":[
	  {"id":"a","title":"A","date":"2030-01-10","startTime":"23:30","endTime":"23:45"},
	  {"id":"b","title":"B","date":"2030-01-10"}
	]}`

	// Act
	got, err := parseInstanceEvents([]byte(body), config.Source{Name: "n"}, remoteSite{Timezone: "Europe/London"}, Run{Clock: testClock})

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
	t.Parallel()
	// Act
	_, err := parseInstanceEvents([]byte(`{"events":[]}`), config.Source{Name: "n"}, remoteSite{Timezone: "Mars/Olympus"}, Run{Clock: testClock})

	// Assert
	if err == nil {
		t.Fatal("want an error for an unknown timezone")
	}
}

func TestInstanceBase(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"https://termine.musterstadt.test":                  "https://termine.musterstadt.test/",
		"https://termine.musterstadt.test/":                 "https://termine.musterstadt.test/",
		"https://user.github.io/kiez":                       "https://user.github.io/kiez/",
		"https://termine.musterstadt.test/data/events.json": "https://termine.musterstadt.test/",
		"https://termine.musterstadt.test/?x=1#termin":      "https://termine.musterstadt.test/",
		"https://user.github.io/kiez/data/events.json":      "https://user.github.io/kiez/",
	}
	for in, want := range cases {
		got, err := instanceBase(in)
		if err != nil || got != want {
			t.Errorf("instanceBase(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "termine.musterstadt.test", "ftp://termine.musterstadt.test", "https://"} {
		if _, err := instanceBase(bad); err == nil {
			t.Errorf("instanceBase(%q) should fail", bad)
		}
	}
}

func TestInstanceSourceFetch(t *testing.T) {
	t.Parallel()
	// Arrange: an instance under a sub path, with site.json.
	future := time.Now().AddDate(0, 0, 2).Format("2006-01-02")
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/kiez/data/events.json":
			fmt.Fprintf(w, `{"format":1,"events":[{"id":"x-1","title":"X","date":%q,"startTime":"18:00","price":{"free":true},"placeId":"bib"}]}`, future)
		case "/kiez/data/site.json":
			fmt.Fprint(w, `{"name":"Kiez","baseUrl":"https://kiez.example","timezone":"Europe/Berlin"}`)
		case "/kiez/data/places.json":
			fmt.Fprint(w, `{"types":[],"places":[{"id":"bib","name":"Bibliothek","lat":52.553,"lon":13.462}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	src := newInstanceSource(config.Source{Name: "kiez", Type: "openlitfass", URL: srv.URL + "/kiez"}, runAt(liveClock))

	// Act
	got, err := src.Fetch(t.Context())

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Title != "X" || got[0].URL != "https://kiez.example/#x-1" || !got[0].Imported {
		t.Fatalf("got %+v", got)
	}
	if l := got[0].Location; l.Lat == nil || l.Lng == nil || *l.Lat != 52.553 || *l.Lng != 13.462 {
		t.Errorf("coordinates of the place not taken over: %+v", l)
	}
	joined := strings.Join(paths, " ")
	if !strings.Contains(joined, "/robots.txt") {
		t.Errorf("robots.txt was not checked: %v", paths)
	}
}

func TestInstanceSourceWorksWithoutSiteJSON(t *testing.T) {
	t.Parallel()
	// Arrange
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/data/events.json" {
			fmt.Fprint(w, `{"events":[{"id":"x-1","title":"X","date":"2030-01-01"}]}`)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	src := newInstanceSource(config.Source{Name: "kiez", URL: srv.URL}, runAt(liveClock))

	// Act
	got, err := src.Fetch(t.Context())

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].URL != srv.URL+"/#x-1" {
		t.Fatalf("got %+v", got)
	}
}

func TestInstanceSourceFailsWithoutEventsJSON(t *testing.T) {
	t.Parallel()
	// Arrange
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	src := newInstanceSource(config.Source{Name: "kiez", URL: srv.URL}, runAt(liveClock))

	// Act
	_, err := src.Fetch(t.Context())

	// Assert
	if err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("want a 404 error, got %v", err)
	}
}

func TestInstanceSourceIsRegistered(t *testing.T) {
	t.Parallel()
	if _, ok := newTypedSource(config.Source{Type: "openlitfass"}, runAt(liveClock)).(*instanceSource); !ok {
		t.Fatal(`type "openlitfass" is not wired up in newTypedSource`)
	}
}

func TestParseInstanceEventsCoordinates(t *testing.T) {
	t.Parallel()
	// Arrange: own coordinates win, a known place fills them, an unknown
	// place or a lone lat leaves the event without.
	body := `{"format":1,"events":[
	  {"id":"own","title":"Own","date":"2030-05-01","location":{"name":"A","lat":52.1,"lng":13.1},"placeId":"bib"},
	  {"id":"place","title":"Place","date":"2030-05-01","location":{"name":"B"},"placeId":"bib"},
	  {"id":"unknown","title":"Unknown","date":"2030-05-01","location":{"name":"C"},"placeId":"weg"},
	  {"id":"half","title":"Half","date":"2030-05-01","location":{"name":"D","lat":52.2}}
	]}`
	geo := parsePlaceGeo([]byte(`{"places":[{"id":"bib","lat":52.553,"lon":13.462},{"id":"weg","lat":0,"lon":0},{"id":"bad","lat":120,"lon":13}]}`), "nachbar", nil)
	site := remoteSite{BaseURL: "https://nachbar.example/", placeGeo: geo}

	// Act
	got, err := parseInstanceEvents([]byte(body), config.Source{Name: "nachbar"}, site, Run{Clock: testClock})

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if len(geo) != 1 {
		t.Errorf("only the valid place should be read: %v", geo)
	}
	want := map[string]string{"own": "52.1,13.1", "place": "52.553,13.462", "unknown": "", "half": ""}
	for _, e := range got {
		have := ""
		if e.Location.Lat != nil && e.Location.Lng != nil {
			have = fmt.Sprintf("%v,%v", *e.Location.Lat, *e.Location.Lng)
		} else if e.Location.Lat != nil || e.Location.Lng != nil {
			have = "half set"
		}
		if have != want[e.Source.SourceID] {
			t.Errorf("%s: coordinates %q, want %q", e.Source.SourceID, have, want[e.Source.SourceID])
		}
	}
}

func TestParsePlaceGeoToleratesBrokenFile(t *testing.T) {
	t.Parallel()
	if geo := parsePlaceGeo([]byte(`<html>`), "nachbar", nil); geo != nil {
		t.Errorf("broken places.json should give no coordinates, got %v", geo)
	}
}

func TestParseInstanceEventsReadsAdvanceAndDoor(t *testing.T) {
	t.Parallel()
	// Arrange
	body := `{"format":1,"events":[{"id":"k-1","title":"Konzert","date":"2030-05-01","startTime":"20:00",
	  "price":{"free":false,"amount":null,"advance":11.34,"door":15}}]}`
	cfg := config.Source{Name: "nachbar", URL: "https://nachbar.example"}

	// Act
	got, err := parseInstanceEvents([]byte(body), cfg, remoteSite{BaseURL: "https://nachbar.example/"}, Run{Clock: testClock})

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	p := got[0].Price
	if p.Free || p.Amount != nil || p.Advance == nil || *p.Advance != 11.34 || p.Door == nil || *p.Door != 15 {
		t.Errorf("price = %+v, want advance 11.34 and door 15", p)
	}
}

// The limits of the other sources apply to the other instance's files too.
func TestParseInstanceEventsLimits(t *testing.T) {
	t.Parallel()
	huge := "[" + strings.Repeat("{},", maxJSONElements) + "{}]"
	for name, tt := range map[string]struct {
		body, want string
		maxEvents  int
	}{
		"too many JSON values": {`{"events":` + huge + `}`, "JSON values", 0},
		"too many items":       {`{"events":[` + strings.Repeat("{},", 10) + `{}]}`, "items in one run", 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := parseInstanceEvents([]byte(tt.body), config.Source{Name: "n"}, remoteSite{}, Run{Clock: testClock, MaxEvents: tt.maxEvents})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want %q", err, tt.want)
			}
		})
	}
	if geo := parsePlaceGeo([]byte(`{"places":`+huge+`}`), "n", nil); geo != nil {
		t.Errorf("oversized places.json should be ignored, got %d places", len(geo))
	}
}

func TestParseInstanceEventsKnowTheirLanguage(t *testing.T) {
	t.Parallel()
	body := `{"events":[{"id":"a","title":"A","date":"2030-01-01","language":"fr","descriptionLanguage":"en"},
	  {"id":"b","title":"B","date":"2030-01-01","language":"<b>","descriptionLanguage":"<b>"}]}`
	for name, tt := range map[string]struct {
		source string
		site   remoteSite
		want   string
	}{
		"source file":              {"it", remoteSite{Language: "en", ContentLanguage: "de"}, "it"},
		"content of the instance":  {"", remoteSite{Language: "en", ContentLanguage: "de"}, "de"},
		"language of the instance": {"", remoteSite{Language: "en"}, "en"},
		"unknown":                  {"", remoteSite{}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := parseInstanceEvents([]byte(body), config.Source{Name: "n", Language: tt.source}, tt.site, Run{Clock: testClock})

			if err != nil || len(got) != 2 {
				t.Fatalf("got %+v, %v", got, err)
			}
			if got[0].Language != "fr" || got[0].DescriptionLanguage != "en" {
				t.Errorf("an event that names its language: %+v", got[0])
			}
			if got[1].Language != tt.want || got[1].DescriptionLanguage != "" {
				t.Errorf("language %q, want %q", got[1].Language, tt.want)
			}
		})
	}
}
