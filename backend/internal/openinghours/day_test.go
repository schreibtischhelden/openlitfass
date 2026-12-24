package openinghours

import (
	"reflect"
	"testing"
	"time"
)

func TestOn(t *testing.T) {
	rules, err := Parse(`Mo-Fr 10:00-18:00; PH off; Sa 10:00-13:00, Sa 14:00-16:00; Dec 24-26 off; Jan 05 unknown "ask"`)
	if err != nil {
		t.Fatal(err)
	}
	day := func(s string) time.Time {
		d, _ := time.Parse("2006-01-02", s)
		return d
	}
	for _, tc := range []struct {
		name    string
		date    string
		holiday bool
		want    Day
	}{
		{"weekday", "2026-12-14", false, Day{Spans: []Span{{600, 1080}}}},
		{"saturday has two spans", "2026-12-12", false, Day{Spans: []Span{{600, 780}, {840, 960}}}},
		{"no rule for sunday", "2026-12-13", false, Day{Off: true}},
		{"public holiday", "2026-12-14", true, Day{Off: true}},
		{"date range", "2026-12-24", false, Day{Off: true}},
		{"unknown", "2027-01-05", false, Day{Unknown: true}},
	} {
		if got := On(rules, day(tc.date), tc.holiday); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: On(%s) = %+v, want %+v", tc.name, tc.date, got, tc.want)
		}
	}
}
