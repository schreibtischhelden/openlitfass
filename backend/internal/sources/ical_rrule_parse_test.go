package sources

import (
	"slices"
	"testing"
	"time"
)

func TestNthDayDayOfMonth(t *testing.T) {
	// March 2025 starts on a Saturday and has 31 days.
	firstWD, dim := time.Saturday, 31
	cases := []struct {
		nd   nthDay
		want int
	}{
		{nthDay{1, time.Saturday}, 1},
		{nthDay{2, time.Saturday}, 8},
		{nthDay{1, time.Monday}, 3},
		{nthDay{5, time.Monday}, 31},
		{nthDay{-1, time.Friday}, 28},
		{nthDay{-1, time.Monday}, 31},
		{nthDay{5, time.Tuesday}, 32}, // no 5th Tuesday: outside the month
	}
	for _, c := range cases {
		if got := c.nd.dayOfMonth(firstWD, dim); got != c.want {
			t.Errorf("%+v: got %d, want %d", c.nd, got, c.want)
		}
	}
}

func TestRRuleUntil(t *testing.T) {
	loc := time.UTC
	to := time.Date(2025, 6, 1, 0, 0, 0, 0, loc)
	cases := []struct {
		until string
		want  time.Time
	}{
		{"", to},
		{"garbage", to},
		{"20250310", time.Date(2025, 3, 11, 0, 0, 0, 0, loc)},          // date-only: inclusive
		{"20250310T180000Z", time.Date(2025, 3, 10, 18, 0, 1, 0, loc)}, // one second past
		{"20260101", to}, // after the window
	}
	for _, c := range cases {
		if got := rruleUntil(c.until, to, loc); !got.Equal(c.want) {
			t.Errorf("UNTIL %q: got %s, want %s", c.until, got, c.want)
		}
	}
}

func TestParseRRuleByDay(t *testing.T) {
	monthly, err := parseMonthlyByDay("2SA,-1FR,")
	if err != nil || !slices.Equal(monthly, []nthDay{{2, time.Saturday}, {-1, time.Friday}}) {
		t.Errorf("monthly BYDAY: got %v, %v", monthly, err)
	}
	if _, err := parseMonthlyByDay("SA"); err == nil {
		t.Error("monthly BYDAY without ordinal: no error")
	}
	weekly, err := parseWeeklyByDay("SU,WE,MO")
	if err != nil || !slices.Equal(weekly, []time.Weekday{time.Monday, time.Wednesday, time.Sunday}) {
		t.Errorf("weekly BYDAY: got %v, %v (want Monday first)", weekly, err)
	}
	if _, err := parseByMonthDay("32"); err == nil {
		t.Error("BYMONTHDAY 32: no error")
	}
}
