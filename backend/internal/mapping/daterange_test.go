package mapping

import (
	"testing"
	"time"

	"openlitfass/backend/internal/model"
)

func TestParseDateRange(t *testing.T) {
	t.Parallel()
	clk := model.FixedClock(time.UTC, time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC))
	for _, tc := range []struct {
		in, first, last string
	}{
		{"05. Dezember 2026 – 15. Januar 2027", "2026-12-05", "2027-01-15"},
		{"05. Dezember 2026\n   – 15. Januar 2027", "2026-12-05", "2027-01-15"},
		{"vom 5. bis zum 8. Mai 2027", "2027-05-05", "2027-05-08"},
		{"5.–8. Dezember 2026", "2026-12-05", "2026-12-08"},
		{"5. Dez. - 15. Jan. 2027", "2026-12-05", "2027-01-15"},
		{"05.12. – 15.01.2027", "2026-12-05", "2027-01-15"},
		{"05.12.26-15.01.27", "2026-12-05", "2027-01-15"},
		{"05.12.2026 18:00 Uhr – So, 13.12.2026", "2026-12-05", "2026-12-13"},
		{"5 December 2026 – 15 January 2027", "2026-12-05", "2027-01-15"},
		{"2026-12-05 – 2027-01-15", "2026-12-05", "2027-01-15"},
		{"2026-12-05/2026-12-07", "2026-12-05", "2026-12-07"},
		{"Ausstellung: 3 März bis 1 April 2027", "2027-03-03", "2027-04-01"},
		// Without a year like other dates without one.
		{"1. März – 3. April", "2027-03-01", "2027-04-03"},
		{"20.12. – 6.1.", "2026-12-20", "2027-01-06"},
		// A single date.
		{"Fr, 18. Dezember 2026, 19:00 Uhr", "2026-12-18", "2026-12-18"},
		{"18.12. 20 Uhr", "2026-12-18", "2026-12-18"},
		{"2026-12-18", "2026-12-18", "2026-12-18"},
		// An end before the start is not a range.
		{"10.12.2026 - 01.12.2026", "2026-12-10", "2026-12-10"},
	} {
		first, last, ok := ParseDateRange(tc.in, clk)
		if !ok || first != tc.first || last != tc.last {
			t.Errorf("ParseDateRange(%q) = %s, %s, %v, want %s, %s", tc.in, first, last, ok, tc.first, tc.last)
		}
	}
	for _, in := range []string{"", "Do.–Mo. 12–19 Uhr", "10.00 - 18.00 Uhr", "31.02.2027", "demnächst"} {
		if first, last, ok := ParseDateRange(in, clk); ok {
			t.Errorf("ParseDateRange(%q) = %s, %s, want no date", in, first, last)
		}
	}
}

func TestLastDay(t *testing.T) {
	t.Parallel()
	clk := model.FixedClock(time.UTC, time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC))
	stamp := FieldRule{Path: "start", Format: "2006-01-02T15:04|2006-01-02"}
	end := FieldRule{Path: "end", Format: "2006-01-02T15:04|2006-01-02"}
	for _, tc := range []struct {
		name  string
		rules Rules
		item  map[string]interface{}
		want  string
	}{
		{"date range", Rules{DateRange: FieldRule{Path: "when"}}, map[string]interface{}{"when": "5.–8. Januar 2027"}, "2027-01-08"},
		{"end date", Rules{Date: FieldRule{Path: "from"}, EndDate: FieldRule{Path: "to"}}, map[string]interface{}{"from": "2026-12-12", "to": "14.12.2026"}, "2026-12-14"},
		{"end date with format", Rules{Date: FieldRule{Path: "from"}, EndDate: FieldRule{Path: "to", Format: "02/01/2006"}}, map[string]interface{}{"from": "2026-12-12", "to": "14/12/2026"}, "2026-12-14"},
		{"end date on the same day", Rules{Date: FieldRule{Path: "from"}, EndDate: FieldRule{Path: "from"}}, map[string]interface{}{"from": "2026-12-12"}, ""},
		{"end days later", Rules{Start: stamp, End: end}, map[string]interface{}{"start": "2026-12-12T18:00", "end": "2026-12-14T00:00"}, "2026-12-13"},
		{"all-day end days later", Rules{Start: stamp, End: end}, map[string]interface{}{"start": "2026-12-12", "end": "2026-12-14"}, "2026-12-14"},
		{"party past midnight", Rules{Start: stamp, End: end}, map[string]interface{}{"start": "2026-12-12T22:00", "end": "2026-12-13T03:00"}, ""},
	} {
		ev := BuildEvent(tc.item, &tc.rules, "t", clk)
		if got := tc.rules.LastDay(tc.item, ev, clk); got != tc.want {
			t.Errorf("%s: LastDay = %q, want %q", tc.name, got, tc.want)
		}
	}
}
