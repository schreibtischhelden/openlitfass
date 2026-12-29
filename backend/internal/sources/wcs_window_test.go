package sources

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/httpfetch"
)

// wcsSite answers like the plugin: one event a week (on the days of weekly),
// "[]" for a range of more than wcsWindowDays.
func wcsSite(t *testing.T, weekly []time.Time, ranges *[]string) http.RoundTripper {
	t.Helper()
	return inMemory(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/wp-admin/admin-ajax.php" {
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()
		*ranges = append(*ranges, q.Get("start")+".."+q.Get("end"))
		start, err1 := time.Parse("2006-01-02", q.Get("start"))
		end, err2 := time.Parse("2006-01-02", q.Get("end"))
		if err1 != nil || err2 != nil {
			t.Errorf("range %q..%q", q.Get("start"), q.Get("end"))
		}
		var items []string
		if end.Sub(start) <= wcsWindowDays*24*time.Hour {
			for i, day := range weekly {
				date := day.Format("2006-01-02")
				if date >= q.Get("start") && date <= q.Get("end") {
					items = append(items, fmt.Sprintf(`{"title":"Kurs","id":1,"timestamp":%d,"start":"%sT10:00:00+00:00","visible":true}`, i, date))
				}
			}
		}
		_, _ = w.Write([]byte("[" + strings.Join(items, ",") + "]"))
	}))
}

func TestWCSFetchRequestsLongRangesInWindows(t *testing.T) {
	// Arrange: a weekly class for half a year.
	today := testClock.LocalNow()
	var weekly []time.Time
	var want []string
	for days := 0; days <= 180; days += 7 {
		day := today.AddDate(0, 0, days)
		weekly = append(weekly, day)
		want = append(want, day.Format("2006-01-02"))
	}
	var ranges []string
	run := runAt(testClock, httpfetch.WithTransport(wcsSite(t, weekly, &ranges)))
	src := newWCSSource(config.Source{Name: "wcs", URL: "https://wcs.example", DaysAhead: 180}, run)

	// Act
	events, err := src.Fetch(context.Background())

	// Assert: every class once, in windows the site answers.
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range events {
		got = append(got, e.Date)
	}
	if !slices.Equal(got, want) {
		t.Errorf("dates = %v, want %v", got, want)
	}
	if len(ranges) != 6 {
		t.Errorf("requests = %v, want 6", ranges)
	}
}

func TestWCSFetchFailsWithoutAnyEvent(t *testing.T) {
	// Arrange
	var ranges []string
	run := runAt(testClock, httpfetch.WithTransport(wcsSite(t, nil, &ranges)))
	src := newWCSSource(config.Source{Name: "wcs", URL: "https://wcs.example", DaysAhead: 60}, run)

	// Act
	events, err := src.Fetch(context.Background())

	// Assert: an error, so that the source's status records it.
	if err == nil || !strings.Contains(err.Error(), "no events from") {
		t.Errorf("events = %v, err = %v, want the error of an empty answer", events, err)
	}
}

func TestWCSFetchRetriesStatus500(t *testing.T) {
	for _, tt := range []struct {
		name     string
		failures int
		wantErr  bool
	}{
		{"a few", wcsAttempts - 1, false},
		{"every attempt", wcsAttempts, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange: the site fails the first requests.
			var ranges []string
			site := wcsSite(t, []time.Time{testClock.LocalNow()}, &ranges)
			requests := 0
			run := runAt(testClock, httpfetch.WithTransport(roundTripper(func(r *http.Request) (*http.Response, error) {
				if r.URL.Path == "/wp-admin/admin-ajax.php" {
					if requests++; requests <= tt.failures {
						return inMemory(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
							w.WriteHeader(http.StatusInternalServerError)
						})).RoundTrip(r)
					}
				}
				return site.RoundTrip(r)
			})))
			src := newWCSSource(config.Source{Name: "wcs", URL: "https://wcs.example"}, run)
			src.retryPause = 0

			// Act
			events, err := src.Fetch(context.Background())

			// Assert
			if (err != nil) != tt.wantErr || (len(events) == 1) == tt.wantErr {
				t.Errorf("events = %v, err = %v, want an error: %t", events, err, tt.wantErr)
			}
		})
	}
}
