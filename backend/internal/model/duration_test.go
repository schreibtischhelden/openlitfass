package model

import "testing"

func TestShownEnd(t *testing.T) {
	for _, c := range []struct {
		event Event
		want  string
	}{
		{Event{StartTime: "20:00", AssumedDuration: 120}, ""},
		{Event{StartTime: "20:00", AssumedDuration: 120, ShowEstimatedEnd: true}, "22:00"},
		{Event{StartTime: "23:00", AssumedDuration: 120, ShowEstimatedEnd: true}, "01:00"},
		{Event{StartTime: "20:00", EndTime: "21:00", AssumedDuration: 120, ShowEstimatedEnd: true}, "21:00"},
		{Event{StartTime: "20:00", ShowEstimatedEnd: true}, ""},
	} {
		if got := c.event.ShownEnd(); got != c.want {
			t.Errorf("ShownEnd(%+v) = %q, want %q", c.event, got, c.want)
		}
	}
}

func TestAssumeDuration(t *testing.T) {
	for _, c := range []struct {
		start, end       string
		parsed, fallback int
		want             int
	}{
		{"20:00", "", 108, 90, 120},
		{"20:00", "", 0, 90, 90},
		{"20:00", "", 0, 0, 0},
		{"20:00", "", 105, 0, 105},
		{"20:00", "", 0, 1, 15},
		{"20:00", "", 5000, 0, MaxDuration},
		{"20:00", "21:00", 108, 90, 0},
		{"", "", 108, 90, 0},
	} {
		e := Event{StartTime: c.start, EndTime: c.end, AssumedDuration: c.parsed}
		e.AssumeDuration(c.fallback)
		if e.AssumedDuration != c.want {
			t.Errorf("start %q, end %q, parsed %d, fallback %d: %d, want %d", c.start, c.end, c.parsed, c.fallback, e.AssumedDuration, c.want)
		}
	}
}
