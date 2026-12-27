package sources

import (
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/httpfetch"
)

func TestInstanceDaysAheadIsForSourcesWithoutOne(t *testing.T) {
	// Arrange: a calendar with an event 50 and one 150 days ahead.
	var calendar strings.Builder
	calendar.WriteString("BEGIN:VCALENDAR\r\nVERSION:2.0\r\n")
	for _, days := range []int{50, 150} {
		fmt.Fprintf(&calendar, "BEGIN:VEVENT\r\nUID:in%d\r\nSUMMARY:in %d days\r\nDTSTART;VALUE=DATE:%s\r\nEND:VEVENT\r\n",
			days, days, testClock.LocalNow().AddDate(0, 0, days).Format("20060102"))
	}
	calendar.WriteString("END:VCALENDAR\r\n")
	run := runAt(testClock, httpfetch.WithTransport(inMemory(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/events.ics" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(calendar.String()))
	}))))

	for _, tt := range []struct {
		name          string
		instance, own int
		want          []string
	}{
		{"neither: no limit but the fallback of iCal", 0, 0, []string{"in 50 days", "in 150 days"}},
		{"instance", 100, 0, []string{"in 50 days"}},
		{"the source's own is larger", 100, 200, []string{"in 50 days", "in 150 days"}},
		{"the source's own is smaller", 200, 100, []string{"in 50 days"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			run := run
			run.DaysAhead = tt.instance
			cfg := config.Source{Name: "cal", Type: "ical", URL: "https://cal.example/events.ics", DaysAhead: tt.own}

			// Act: the calendar is first, the inbox follows.
			events, err := All(config.Loaded{Configs: []config.Source{cfg}}, filepath.Join(t.TempDir(), "inbox"), "", run)[0].Fetch(t.Context())

			// Assert
			if err != nil {
				t.Fatal(err)
			}
			var titles []string
			for _, e := range events {
				titles = append(titles, e.Title)
			}
			if !slices.Equal(titles, tt.want) {
				t.Errorf("events = %v, want %v", titles, tt.want)
			}
		})
	}
}
