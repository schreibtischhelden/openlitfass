package sources

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"openlitfass/backend/internal/model"
)

func TestParseRunningTime(t *testing.T) {
	for text, want := range map[string]int{
		"108": 108, " 108 min ": 108, "108 Min.": 108, "90 Minuten": 90, "1:48": 108, "PT1H48M": 108, "PT90M": 90, "pt2h": 120,
		"": 0, "0": 0, "abc": 0, "1:75": 0, "PT": 0, "P1D": 0, "2 Stunden": 0, "99999": 0, "1441": 0, "-5": 0,
	} {
		got, ok := parseRunningTime(text)
		if ok != (want > 0) || (ok && got != want) {
			t.Errorf("parseRunningTime(%q) = %d, %v; want %d", text, got, ok, want)
		}
	}
}

func TestReadDurations(t *testing.T) {
	var out bytes.Buffer
	events := []model.Event{{DurationText: "108"}, {DurationText: "long"}, {DurationText: "very long"}, {}}
	readDurations(events, "kino", nil, slog.New(slog.NewTextHandler(&out, nil)))
	if events[0].AssumedDuration != 108 || events[1].AssumedDuration != 0 {
		t.Errorf("events = %+v", events)
	}
	if got := out.String(); strings.Count(got, "\n") != 1 || !strings.Contains(got, "events=2") || !strings.Contains(got, "source=kino") {
		t.Errorf("log = %q", got)
	}
}

func TestReadDurationsExtra(t *testing.T) {
	// Arrange
	extra := 10
	events := []model.Event{{DurationText: "108"}, {DurationText: "soon"}, {}}

	// Act
	readDurations(events, "kino", &extra, nil)

	// Assert
	for i, want := range []int{118, 0, 0} {
		if events[i].AssumedDuration != want {
			t.Errorf("event %d: %d, want %d", i, events[i].AssumedDuration, want)
		}
	}
}
