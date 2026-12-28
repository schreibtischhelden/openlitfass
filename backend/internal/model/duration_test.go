package model

import "testing"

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
