package sources

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/mapping"
	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/textclean"
)

// lowerEventLimit sets the event limit to n for one test; the item limit
// is ten times as much.
func lowerEventLimit(t *testing.T, n int) {
	t.Helper()
	SetMaxEventsPerSource(n)
	t.Cleanup(func() { SetMaxEventsPerSource(0) })
}

func wantItemLimitError(t *testing.T, err error) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), "items in one run") {
		t.Fatalf("err = %v, want the item limit error", err)
	}
}

func TestApplyLimitsKeepsTheEarliestDates(t *testing.T) {
	// Arrange: five events, not in date order.
	var events []model.Event
	for _, d := range []string{"2026-12-05", "2026-12-01", "2026-12-03", "2026-12-03", "2026-12-02"} {
		events = append(events, model.Event{Title: "E " + d, Date: d})
	}

	// Act
	got := applyLimits("test", events, 3)

	// Assert: the three earliest, in their original order; only one of the
	// two events on the last day that fits.
	var dates []string
	for _, e := range got {
		dates = append(dates, e.Date)
	}
	if want := "2026-12-01 2026-12-03 2026-12-02"; strings.Join(dates, " ") != want {
		t.Errorf("dates = %v, want %s", dates, want)
	}
}

func TestApplyLimitsDropsItemsThatCannotBeShown(t *testing.T) {
	// Arrange
	events := []model.Event{
		{Title: "", Date: "2026-12-01"},
		{Title: "No date"},
		{Title: "Bad date", Date: "tomorrow"},
		{Title: "Fine", Date: "2026-12-01"},
	}

	// Act
	got := applyLimits("test", events, 10)

	// Assert
	if len(got) != 1 || got[0].Title != "Fine" {
		t.Errorf("got %+v, want only the event with title and date", got)
	}
}

func TestApplyLimitsCutsOverLongFields(t *testing.T) {
	// Arrange
	long := strings.Repeat("Wort ", 100_000)
	ev := model.Event{
		Title:       long,
		Description: long,
		Category:    long,
		Categories:  []string{long, "Kurz"},
		Date:        "2026-12-01",
		StartTime:   long,
		EndTime:     "20:00",
		Location:    model.Location{Name: long, Address: long},
		Organizer:   long,
		Place:       long,
		URL:         "https://example.org/" + long,
		Image:       "https://example.org/bild.jpg",
	}

	// Act
	got := applyLimits("test", []model.Event{ev}, 10)

	// Assert
	if len(got) != 1 {
		t.Fatalf("got %d events, want 1", len(got))
	}
	e := got[0]
	for name, f := range map[string]struct {
		value string
		limit int
	}{
		"title":       {e.Title, maxTitleRunes},
		"description": {e.Description, textclean.MaxDescriptionRunes},
		"category":    {e.Category, maxCategoryRunes},
		"categories":  {e.Categories[0], maxCategoryRunes},
		"location":    {e.Location.Name, maxNameRunes},
		"address":     {e.Location.Address, maxAddressRunes},
		"organizer":   {e.Organizer, maxNameRunes},
		"place":       {e.Place, maxNameRunes},
	} {
		// Truncate appends " …" to what it keeps.
		if n := utf8.RuneCountInString(f.value); n == 0 || n > f.limit+2 {
			t.Errorf("%s has %d characters, want 1 to %d", name, n, f.limit+2)
		}
	}
	if e.StartTime != "" || e.URL != "" {
		t.Errorf("startTime %.20q and url %.20q should be dropped", e.StartTime, e.URL)
	}
	if e.EndTime != "20:00" || e.Image != "https://example.org/bild.jpg" || e.Categories[1] != "Kurz" {
		t.Errorf("fields within the limits changed: %q %q %q", e.EndTime, e.Image, e.Categories[1])
	}
}

func TestApplyLimitsLeavesACutDescriptionAlone(t *testing.T) {
	// Arrange: CleanMultiline cuts at MaxDescriptionRunes and appends " …".
	desc := textclean.CleanMultiline(strings.Repeat("Wort ", 1000))
	events := []model.Event{{Title: "T", Date: "2026-12-01", Description: desc}}

	// Act
	got := applyLimits("test", events, 10)

	// Assert
	if got[0].Description != desc {
		t.Errorf("description was cut a second time")
	}
}

func TestCheckJSONSize(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		wantErr bool
	}{
		{"ordinary document", `{"items":[{"title":"a, b, c"},{"title":"[x]"}]}`, false},
		{"commas and brackets inside strings do not count", `["` + strings.Repeat(`,[{\"`, maxJSONElements) + `"]`, false},
		{"too many empty items", `{"items":[` + strings.Repeat("{},", maxJSONElements/2) + `{}]}`, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			err := checkJSONSize([]byte(tt.body))

			// Assert
			if (err != nil) != tt.wantErr {
				t.Errorf("err = %v, want error: %t", err, tt.wantErr)
			}
		})
	}
}

func TestSourcesFailOverTheItemLimit(t *testing.T) {
	// 10 events per source, so 100 items per run.
	const items = 101
	now := time.Now()
	titleMapping := &mapping.SourceMapping{Title: mapping.FieldRule{Path: "title"}}

	t.Run("json", func(t *testing.T) {
		// Arrange
		lowerEventLimit(t, 10)
		source := `{"type":"json","itemsPath":"items","mapping":{"title":{"path":"title"}}}`
		sample := `{"items":[` + strings.Repeat("{},", items-1) + `{}]}`

		// Act
		_, err := RunSample([]byte(source), []byte(sample), SampleOptions{})

		// Assert
		wantItemLimitError(t, err)
	})
	t.Run("rss", func(t *testing.T) {
		// Arrange
		lowerEventLimit(t, 10)
		body := "<rss><channel>" + strings.Repeat("<item/>", items) + "</channel></rss>"

		// Act
		_, err := parseRSS([]byte(body), config.SourceConfig{Name: "t", Mapping: titleMapping}, fixedClock(now))

		// Assert
		wantItemLimitError(t, err)
	})
	t.Run("html", func(t *testing.T) {
		// Arrange
		lowerEventLimit(t, 10)
		body := "<ul>" + strings.Repeat("<li>x</li>", items) + "</ul>"
		cfg := config.SourceConfig{Name: "t", URL: "https://example.org/", ItemSelector: "li", Mapping: titleMapping}

		// Act
		_, err := parseHTMLEvents(body, cfg, fixedClock(now))

		// Assert
		wantItemLimitError(t, err)
	})
	t.Run("ical events", func(t *testing.T) {
		// Arrange
		lowerEventLimit(t, 10)
		body := cal(strings.Repeat("BEGIN:VEVENT\r\nEND:VEVENT\r\n", items))
		from, to := icalWindow("2026-12-01", 30)

		// Act
		_, err := parseICal(body, config.SourceConfig{Name: "t"}, from, to, fixedClock(now))

		// Assert
		wantItemLimitError(t, err)
	})
	t.Run("ical recurrence across the calendar", func(t *testing.T) {
		// Arrange: 5 daily series, each within maxOccurrences, together 150
		// events in a window of 30 days.
		lowerEventLimit(t, 10)
		var series strings.Builder
		for i := 0; i < 5; i++ {
			fmt.Fprintf(&series, "BEGIN:VEVENT\r\nUID:s%d\r\nSUMMARY:Kurs\r\nDTSTART:20261201T100000Z\r\nRRULE:FREQ=DAILY\r\nEND:VEVENT\r\n", i)
		}
		from, to := icalWindow("2026-12-01", 30)

		// Act
		_, err := parseICal(cal(series.String()), config.SourceConfig{Name: "t"}, from, to, fixedClock(now))

		// Assert
		wantItemLimitError(t, err)
	})
	t.Run("wcs", func(t *testing.T) {
		// Arrange
		lowerEventLimit(t, 10)
		body := "[" + strings.Repeat("{},", items-1) + "{}]"

		// Act
		_, err := parseWCS([]byte(body), config.SourceConfig{Name: "t"}, fixedClock(now))

		// Assert
		wantItemLimitError(t, err)
	})
}

func TestResponsesFailOverTheStructureLimit(t *testing.T) {
	now := time.Now()
	tests := []struct {
		name  string
		parse func() error
	}{
		{"rss", func() error {
			body := "<rss><channel><item>" + strings.Repeat("<a/>", maxXMLTags) + "</item></channel></rss>"
			_, err := parseRSS([]byte(body), config.SourceConfig{Name: "t"}, fixedClock(now))
			return err
		}},
		{"html", func() error {
			body := strings.Repeat("<i>x", maxHTMLTags+1)
			_, err := parseHTMLEvents(body, config.SourceConfig{Name: "t", ItemSelector: "li"}, fixedClock(now))
			return err
		}},
		{"html step", func() error {
			body := strings.Repeat("<i>x", maxHTMLTags+1)
			_, err := collectHTML([]byte(body), "https://example.org/", map[string]config.CollectRule{"id": {Selector: "i"}})
			return err
		}},
		{"json step", func() error {
			body := "[" + strings.Repeat("0,", maxJSONElements) + "0]"
			_, err := collectJSON([]byte(body), map[string]config.CollectRule{"id": {Path: "*"}})
			return err
		}},
		{"ical", func() error {
			body := cal(strings.Repeat("A:\n", maxICalLines))
			from, to := icalWindow("2026-12-01", 30)
			_, err := parseICal(body, config.SourceConfig{Name: "t"}, from, to, fixedClock(now))
			return err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			err := tt.parse()

			// Assert
			if err == nil || !strings.Contains(err.Error(), "holds more than") {
				t.Errorf("err = %v, want the structure limit error", err)
			}
		})
	}
}
