package model

import (
	"strings"
	"testing"
	"time"
)

func TestLoadLocation(t *testing.T) {
	for name, tt := range map[string]struct{ in, want string }{
		"empty is the default": {"", DefaultTimezone},
		"named zone":           {"America/New_York", "America/New_York"},
	} {
		t.Run(name, func(t *testing.T) {
			// Act
			loc, err := LoadLocation(tt.in)

			// Assert
			if err != nil {
				t.Fatal(err)
			}
			if loc.String() != tt.want {
				t.Errorf("LoadLocation(%q) = %s, want %s", tt.in, loc, tt.want)
			}
		})
	}
}

func TestLoadLocationUnknown(t *testing.T) {
	// Act
	_, err := LoadLocation("Mars/Olympus")

	// Assert
	if err == nil || !strings.Contains(err.Error(), `"Mars/Olympus"`) {
		t.Fatalf("err = %v, want one naming the zone", err)
	}
}

func TestClockTodayAroundMidnight(t *testing.T) {
	newYork, err := LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	// 04:59 UTC is 23:59 in New York (and already the next day in Berlin);
	// 05:01 UTC is 00:01 in New York.
	for name, tt := range map[string]struct {
		now       time.Time
		today     string
		wantClock string
	}{
		"before midnight": {time.Date(2026, 12, 22, 4, 59, 0, 0, time.UTC), "2026-12-21", "23:59"},
		"after midnight":  {time.Date(2026, 12, 22, 5, 1, 0, 0, time.UTC), "2026-12-22", "00:01"},
	} {
		t.Run(name, func(t *testing.T) {
			// Arrange
			clk := FixedClock(newYork, tt.now)

			// Act
			today := clk.Today()
			date, clock := clk.LocalParts(clk.Now())

			// Assert
			if today != tt.today || date != tt.today || clock != tt.wantClock {
				t.Errorf("Today = %s, LocalParts = %s %s; want %s %s", today, date, clock, tt.today, tt.wantClock)
			}
		})
	}
}

func TestClockFrozen(t *testing.T) {
	// Arrange
	calls := 0
	clk := Clock{Loc: time.UTC, Now: func() time.Time {
		calls++
		return time.Date(2026, 1, 1, 0, 0, calls, 0, time.UTC)
	}}

	// Act
	frozen := clk.Frozen()

	// Assert
	if a, b := frozen.Now(), frozen.Now(); !a.Equal(b) || calls != 1 {
		t.Errorf("frozen clock moved: %v, %v (%d calls)", a, b, calls)
	}
}

func TestEndsNextDay(t *testing.T) {
	cases := []struct {
		start, end string
		want       bool
	}{
		{"22:00", "02:00", true},
		{"20:00", "00:00", true},
		{"22:00", "22:00", false},
		{"20:00", "22:00", false},
		{"", "02:00", false},
		{"22:00", "", false},
		{"22:00", "26:00", false},
	}
	for _, tc := range cases {
		if got := EndsNextDay(tc.start, tc.end); got != tc.want {
			t.Errorf("EndsNextDay(%q, %q) = %v, want %v", tc.start, tc.end, got, tc.want)
		}
	}
}

func TestEndClock(t *testing.T) {
	cases := []struct {
		name, endDate, endTime, want string
	}{
		{"same day", "2026-12-31", "23:00", "23:00"},
		{"past midnight", "2027-01-01", "02:00", "02:00"},
		{"later time days later", "2027-01-03", "23:00", "23:00"},
		{"earlier time days later", "2027-01-03", "18:00", ""},
	}
	for _, tc := range cases {
		if got := EndClock("2026-12-31", "22:00", tc.endDate, tc.endTime); got != tc.want {
			t.Errorf("%s: EndClock = %q, want %q", tc.name, got, tc.want)
		}
	}
}
