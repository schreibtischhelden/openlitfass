package sources

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/mapping"
	"openlitfass/backend/internal/model"
)

// Thursday, 10 December 2026.
var rangeNow = time.Date(2026, 12, 10, 12, 0, 0, 0, testLoc)

func exhibitionSource(hours string, daysAhead int) config.Source {
	return config.Source{
		Name:         "kunsthaus",
		ItemSelector: ".vevent",
		Hours:        hours,
		DaysAhead:    daysAhead,
		Extract: map[string]config.ExtractRule{
			"title":    {Selector: "h2"},
			"when":     {Selector: "time.dtstart"},
			"location": {Selector: ".location"},
		},
		Mapping: &mapping.Rules{
			Title:        mapping.FieldRule{Path: "title"},
			DateRange:    mapping.FieldRule{Path: "when"},
			LocationName: mapping.FieldRule{Path: "location"},
		},
	}
}

func testHoursBook() *HoursBook {
	return LoadHoursBook(filepath.Join("testdata", "exhibitions-places.json"),
		filepath.Join("testdata", "exhibitions-holidays.json"), fixedClock(rangeNow), nil)
}

// exhibitionDays parses the fixture and returns "date start-end" per title.
func exhibitionDays(t *testing.T, cfg config.Source, book *HoursBook) map[string][]string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "exhibitions.html"))
	if err != nil {
		t.Fatal(err)
	}
	events, err := parseHTMLEvents(string(body), cfg, fixedClock(rangeNow), 0, book)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for _, e := range events {
		out[e.Title] = append(out[e.Title], e.Date+" "+e.StartTime+"-"+e.EndTime)
	}
	return out
}

func assertDays(t *testing.T, got, want []string) {
	t.Helper()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestRangeWithoutHoursIsEveryDayAllDay(t *testing.T) {
	t.Parallel()
	got := exhibitionDays(t, exhibitionSource("", 4), nil)

	// Running since 1 December: from today, to the end of the window.
	assertDays(t, got["Winterschau"], []string{"2026-12-10 -", "2026-12-11 -", "2026-12-12 -", "2026-12-13 -"})
	assertDays(t, got["Farbe und Form"], []string{"2026-12-10 -", "2026-12-11 -", "2026-12-12 -", "2026-12-13 -", "2026-12-14 -"})
	// A single date stays as it is, a range that is over keeps its first
	// day, which the common filters drop.
	assertDays(t, got["Eröffnung"], []string{"2026-12-20 -"})
	assertDays(t, got["Herbstschau"], []string{"2026-10-01 -"})
}

func TestRangeUsesPlaceHoursAndHolidays(t *testing.T) {
	t.Parallel()
	got := exhibitionDays(t, exhibitionSource("Mo-Su 09:00-10:00", 24), testHoursBook())

	// The place is open Thursday to Monday, not on public holidays; its
	// hours go before the source's.
	want := []string{
		"2026-12-10 12:00-19:00", "2026-12-11 12:00-19:00", "2026-12-12 12:00-19:00", "2026-12-13 12:00-19:00", "2026-12-14 12:00-19:00",
		"2026-12-17 12:00-19:00", "2026-12-18 12:00-19:00", "2026-12-19 12:00-19:00", "2026-12-20 12:00-19:00", "2026-12-21 12:00-19:00",
		"2026-12-24 12:00-19:00", "2026-12-27 12:00-19:00", "2026-12-28 12:00-19:00",
		"2026-12-31 12:00-19:00", "2027-01-02 12:00-19:00", "2027-01-03 12:00-19:00",
	}
	assertDays(t, got["Farbe und Form"], want)
	// A place without hours: the source's.
	assertDays(t, got["Winterschau"], []string{"2026-12-10 09:00-10:00", "2026-12-11 09:00-10:00", "2026-12-12 09:00-10:00", "2026-12-13 09:00-10:00"})
}

func TestRangeEventHoursGoFirst(t *testing.T) {
	t.Parallel()
	cfg := exhibitionSource("Mo-Su 09:00-10:00", 3)
	cfg.Mapping.Hours = mapping.FieldRule{Default: "Fr 10:00-12:00, 13:00-20:00; Sa 22:00-02:00"}

	got := exhibitionDays(t, cfg, testHoursBook())

	// The first opening to the last closing.
	assertDays(t, got["Winterschau"], []string{"2026-12-11 10:00-20:00", "2026-12-12 22:00-02:00"})
}

func TestRangeWithoutOpeningDayKeepsEveryDay(t *testing.T) {
	t.Parallel()
	// A weekend show at a venue that only lists weekdays off the range.
	cfg := exhibitionSource("2025 Jan 01 10:00-12:00", 1)

	got := exhibitionDays(t, cfg, nil)

	assertDays(t, got["Winterschau"], []string{"2026-12-10 -", "2026-12-11 -"})
}

func TestRangeIsCapped(t *testing.T) {
	t.Parallel()
	cfg := exhibitionSource("", 5000)
	cfg.Mapping.DateRange = mapping.FieldRule{Default: "01.01.2026 - 31.12.2035"}

	got := exhibitionDays(t, cfg, nil)

	days := got["Eröffnung"]
	if len(days) != maxOccurrences || days[0] != "2026-12-10 -" {
		t.Errorf("got %d days from %q, want %d from today", len(days), days[0], maxOccurrences)
	}
}

func TestRangeCountsAgainstTheEventLimit(t *testing.T) {
	t.Parallel()
	cfg := exhibitionSource("", 400)
	cfg.Mapping.DateRange = mapping.FieldRule{Default: "01.01.2026 - 31.12.2035"}
	body := "<ul>" + strings.Repeat(`<li class="vevent"><h2>x</h2></li>`, 3) + "</ul>"

	_, err := parseHTMLEvents(body, cfg, fixedClock(rangeNow), 10, nil)

	if err == nil {
		t.Error("want an error for more events than the limit allows")
	}
}

func TestRangeIDsAreStablePerDay(t *testing.T) {
	t.Parallel()
	ids := func(hours string, rule mapping.FieldRule) []string {
		cfg := exhibitionSource(hours, 1)
		cfg.Mapping.SourceID = rule
		body, err := os.ReadFile(filepath.Join("testdata", "exhibitions.html"))
		if err != nil {
			t.Fatal(err)
		}
		events, err := parseHTMLEvents(string(body), cfg, fixedClock(rangeNow), 0, nil)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range events {
			if e.Title == "Winterschau" {
				out = append(out, e.Source.SourceID)
			}
		}
		return out
	}

	assertDays(t, ids("", mapping.FieldRule{Path: "title"}), []string{"Winterschau|2026-12-10", "Winterschau|2026-12-11"})
	// Without ids of its own, changed hours keep them.
	want := []string{"2026-12-01|Winterschau|Atelierhaus Nord|2026-12-10", "2026-12-01|Winterschau|Atelierhaus Nord|2026-12-11"}
	assertDays(t, ids("", mapping.FieldRule{}), want)
	assertDays(t, ids("10:00-12:00", mapping.FieldRule{}), want)
}

func TestRangeSourceHoursMustParse(t *testing.T) {
	t.Parallel()
	for _, hours := range []string{"Do-Mo 12-19 Uhr", "PH off"} {
		_, err := parseHTMLEvents("<ul></ul>", exhibitionSource(hours, 0), fixedClock(rangeNow), 0, nil)
		if err == nil {
			t.Errorf("hours %q: want an error", hours)
		}
	}
}

func TestRangeFromRSSAndJSON(t *testing.T) {
	t.Parallel()
	feed := `<rss><channel><item><title>Schau</title><period>11.–12.12.2026</period></item></channel></rss>`
	cfg := config.Source{Name: "t", Hours: "14:00-16:00", Mapping: &mapping.Rules{
		Title: mapping.FieldRule{Path: "title"}, DateRange: mapping.FieldRule{Path: "period"},
	}}
	sample := `[{"title":"Schau","from":"2026-12-11","to":"2026-12-12"}]`
	jsonCfg := config.Source{Name: "t", Type: "json", Hours: "14:00-16:00", Mapping: &mapping.Rules{
		Title: mapping.FieldRule{Path: "title"}, Date: mapping.FieldRule{Path: "from"}, EndDate: mapping.FieldRule{Path: "to"},
	}}

	fromRSS, err := parseRSS([]byte(feed), cfg, fixedClock(rangeNow), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	fromJSON, err := parseSample(jsonCfg, []byte(sample), fixedClock(rangeNow))
	if err != nil {
		t.Fatal(err)
	}

	for _, events := range [][]model.Event{fromRSS, fromJSON} {
		var got []string
		for _, e := range events {
			got = append(got, e.Date+" "+e.StartTime+"-"+e.EndTime)
		}
		assertDays(t, got, []string{"2026-12-11 14:00-16:00", "2026-12-12 14:00-16:00"})
	}
}

func TestICalMultiDayEventUsesPlaceHours(t *testing.T) {
	t.Parallel()
	body := cal("BEGIN:VEVENT\r\nUID:expo\r\nSUMMARY:Ausstellung\r\nLOCATION:Galerie am Teich\r\nDTSTART;VALUE=DATE:20261214\r\nDTEND;VALUE=DATE:20261219\r\nEND:VEVENT\r\n")
	from, to := icalWindow("2026-12-10", 30)

	events, err := parseICal(body, config.Source{Name: "t"}, from, to, fixedClock(rangeNow), 0, nil, testHoursBook())
	if err != nil {
		t.Fatal(err)
	}

	var got []string
	for _, e := range events {
		got = append(got, e.Date+" "+e.StartTime+"-"+e.EndTime+" "+e.Source.SourceID)
	}
	assertDays(t, got, []string{
		"2026-12-14 12:00-19:00 expo|2026-12-14", "2026-12-17 12:00-19:00 expo|2026-12-17", "2026-12-18 12:00-19:00 expo|2026-12-18",
	})
}
