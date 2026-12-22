package sources

import (
	"strings"
	"testing"
	"unicode/utf8"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/textclean"
)

func TestParseWCSCutsLongExcerpt(t *testing.T) {
	t.Parallel()
	// Arrange
	excerpt := "<p>" + strings.Repeat("Ein langer Kurstext. ", 5000) + "</p>"
	body := `[{"title":"Yoga","id":7,"timestamp":1,"start":"2026-12-08T18:30:00+00:00","end":"2026-12-08T20:00:00+00:00","visible":true,"excerpt":"` + excerpt + `"}]`

	// Act
	events, err := parseWCS([]byte(body), config.SourceConfig{Name: "wcs"}, liveClock, 0)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("got %d events, want 1", len(events))
	}
	desc := events[0].Description
	if n := utf8.RuneCountInString(desc); n > textclean.MaxDescriptionRunes+2 {
		t.Errorf("description has %d characters, want at most %d", n, textclean.MaxDescriptionRunes+2)
	}
	if !strings.HasPrefix(desc, "Ein langer Kurstext.") || !strings.HasSuffix(desc, "…") {
		t.Errorf("description = %.40q … %q, want the cut plain text", desc, desc[len(desc)-10:])
	}
}

func TestParseWCSMapsEvent(t *testing.T) {
	t.Parallel()
	// Arrange
	body := `[
		{"title":"Yoga","id":7,"timestamp":1765218600,"start":"2026-12-08T18:30:00+00:00","end":"2026-12-08T20:00:00+00:00","visible":false,
		 "excerpt":"<!-- wp:paragraph --><p>Sanft &amp; ruhig</p><!-- /wp:paragraph -->","permalink":"https://example.org/yoga",
		 "terms":{"wcs_type":[{"slug":"bewegung","name":"Bewegung"}],"wcs_room":[{"slug":"saal","name":"Saal"}]}},
		{"title":"Ohne Beginn"}
	]`
	cfg := config.SourceConfig{Name: "wcs", LocationDefault: "Haus, Weg 1, 13086 Berlin", CategoryMap: map[string]string{"bewegung": "Sport"}}

	// Act
	events, err := parseWCS([]byte(body), cfg, liveClock, 0)

	// Assert: the entry without a start is skipped.
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("got %d events, want 1", len(events))
	}
	e := events[0]
	checks := map[string][2]string{
		"title":       {e.Title, "Yoga"},
		"description": {e.Description, "Sanft & ruhig"},
		"category":    {e.Category, "Sport"},
		"date":        {e.Date, "2026-12-08"},
		"start":       {e.StartTime, "18:30"},
		"end":         {e.EndTime, "20:00"},
		"address":     {e.Location.Address, "Haus, Saal, Weg 1, 13086 Berlin"},
		"url":         {e.URL, "https://example.org/yoga"},
		"sourceId":    {e.Source.SourceID, "7-1765218600"},
	}
	for name, c := range checks {
		if c[0] != c[1] {
			t.Errorf("%s = %q, want %q", name, c[0], c[1])
		}
	}
	if !e.Cancelled {
		t.Errorf("an entry that is not visible should be cancelled")
	}
}

func TestParseWCSAnswers(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		body    string
		wantErr bool
	}{
		{"null is an empty schedule", "null", false},
		{"empty array", "[]", false},
		{"object instead of array", `{"error":"nope"}`, true},
		{"entry of the wrong type", `["x"]`, true},
		{"truncated", `[{"title":"Yoga"`, true},
		{"empty answer", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			events, err := parseWCS([]byte(tt.body), config.SourceConfig{Name: "wcs"}, liveClock, 0)

			// Assert
			if (err != nil) != tt.wantErr || len(events) != 0 {
				t.Errorf("events = %d, err = %v, want error: %t", len(events), err, tt.wantErr)
			}
		})
	}
}
