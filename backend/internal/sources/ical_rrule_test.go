package sources

import (
	"strings"
	"testing"
	"time"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/model"
)

func TestICalRRule(t *testing.T) {
	t.Parallel()
	body := cal(
		// Every Tuesday and Thursday 18:00, from 2026-11-03, except 2026-11-26.
		"BEGIN:VEVENT\r\nUID:weekly\r\nSUMMARY:Chor\r\nDTSTART;TZID=Europe/Berlin:20261103T180000\r\nDTEND;TZID=Europe/Berlin:20261103T193000\r\n"+
			"RRULE:FREQ=WEEKLY;BYDAY=TU,TH\r\nEXDATE;TZID=Europe/Berlin:20261126T180000\r\nEND:VEVENT\r\n",
		// Override: the 2026-12-01 occurrence moved to 19:00.
		"BEGIN:VEVENT\r\nUID:weekly\r\nSUMMARY:Chor (später)\r\nRECURRENCE-ID;TZID=Europe/Berlin:20261201T180000\r\n"+
			"DTSTART;TZID=Europe/Berlin:20261201T190000\r\nDTEND;TZID=Europe/Berlin:20261201T203000\r\nEND:VEVENT\r\n",
		// Monthly, 3 times in total.
		"BEGIN:VEVENT\r\nUID:monthly\r\nSUMMARY:Repair\r\nDTSTART:20261015T140000\r\nRRULE:FREQ=MONTHLY;COUNT=3\r\nEND:VEVENT\r\n",
	)
	from, to := icalWindow("2026-11-20", 14) // 20.11. - 03.12.
	evs, _ := parseICal(body, config.Source{Name: "t"}, from, to, liveClock, 0, nil)
	var got []string
	for _, e := range evs {
		got = append(got, e.Date+" "+e.StartTime+" "+e.Title)
	}
	// 26.11. is an EXDATE, 01.12. 18:00 is replaced by the 19:00 override,
	// and the monthly series (15.10., 15.11., 15.12.) has nothing in the window.
	expect := map[string]bool{
		"2026-11-24 18:00 Chor":          true,
		"2026-12-03 18:00 Chor":          true,
		"2026-12-01 19:00 Chor (später)": true,
	}
	if len(got) != len(expect) {
		t.Fatalf("got %v", got)
	}
	for _, g := range got {
		if !expect[g] {
			t.Errorf("unexpected occurrence %q (got %v)", g, got)
		}
	}
	ids := map[string]bool{}
	for _, e := range evs {
		if ids[e.Source.SourceID] {
			t.Errorf("duplicate source id %q", e.Source.SourceID)
		}
		ids[e.Source.SourceID] = true
	}
	if !ids["weekly|20261201T170000"] {
		t.Errorf("override should keep the id of the replaced occurrence, ids: %v", ids)
	}
}

func TestICalUnsupportedRRuleFallsBack(t *testing.T) {
	t.Parallel()
	body := cal("BEGIN:VEVENT\r\nUID:x\r\nSUMMARY:Nth\r\nDTSTART:20261201T100000\r\nRRULE:FREQ=MONTHLY;BYDAY=MO\r\nEND:VEVENT\r\n")
	from, to := icalWindow("2026-11-20", 90)
	evs, _ := parseICal(body, config.Source{Name: "t"}, from, to, liveClock, 0, nil)
	if len(evs) != 1 || evs[0].Date != "2026-12-01" {
		t.Fatalf("want only the first occurrence, got %+v", evs)
	}
}

// A series with more than maxOccurrences dates behind it must still show
// the dates inside the window.
func TestICalOldSeriesStillShowsItsDates(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		dtstart string
		rrule   string
		want    int // events in a window of 90 days from 2026-12-06
	}{
		{"daily for two years", "20241206T100000", "FREQ=DAILY", 90},
		{"daily for thirty years, open end", "19961206T100000", "FREQ=DAILY;UNTIL=99991231T235959Z", 90},
		{"daily for thirty years, huge count", "19961206T100000", "FREQ=DAILY;COUNT=2000000000", 90},
		{"every weekday for thirty years", "19961206T100000", "FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR,SA,SU;COUNT=999999999", 90},
		{"weekly for thirty years", "19961206T100000", "FREQ=WEEKLY", 13},
		{"every second day since year 1", "00010101T100000", "FREQ=DAILY;INTERVAL=2", 45},
		{"daily series that ended before the window", "20241206T100000", "FREQ=DAILY;COUNT=700", 0},
		{"daily series whose count ends inside the window", "20241206T100000", "FREQ=DAILY;COUNT=740", 10},
		{"weekly series whose count ends inside the window", "20241202T100000", "FREQ=WEEKLY;BYDAY=MO,WE,FR;COUNT=320", 5},
	}
	from, to := icalWindow("2026-12-06", 90)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			body := cal("BEGIN:VEVENT\r\nUID:old\r\nSUMMARY:Reihe\r\nDTSTART;TZID=Europe/Berlin:" + tt.dtstart + "\r\nRRULE:" + tt.rrule + "\r\nEND:VEVENT\r\n")

			// Act
			evs, err := parseICal(body, config.Source{Name: "t"}, from, to, liveClock, 0, nil)

			// Assert
			if err != nil {
				t.Fatal(err)
			}
			if len(evs) != tt.want {
				t.Fatalf("got %d events, want %d", len(evs), tt.want)
			}
			if tt.want > 0 && (evs[0].Date < "2026-12-06" || evs[0].Date > "2026-12-12" || evs[0].StartTime != "10:00") {
				t.Errorf("first event on %s at %s, want the first week of the window at 10:00", evs[0].Date, evs[0].StartTime)
			}
		})
	}
}

// Skipping ahead to the window must give the same dates as walking through
// the series from DTSTART.
//
//nolint:gocognit // existing code over the size and complexity limits, reduced on its next change (#238)
func TestExpandRRuleSkipsAheadWithoutChangingTheDates(t *testing.T) {
	t.Parallel()
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2024, 3, 27, 2, 30, 0, 0, berlin) // a Wednesday; 02:30 does not exist on 2024-03-31
	to := time.Date(2026, 12, 20, 0, 0, 0, 0, berlin)
	ex := map[int64]bool{time.Date(2026, 11, 4, 2, 30, 0, 0, berlin).Unix(): true}
	rules := []string{
		"FREQ=DAILY;INTERVAL=3",
		"FREQ=DAILY;INTERVAL=3;COUNT=320",
		"FREQ=WEEKLY",
		"FREQ=WEEKLY;INTERVAL=2;COUNT=69",
		"FREQ=WEEKLY;BYDAY=MO,WE,FR",
		"FREQ=WEEKLY;BYDAY=MO,WE,FR;COUNT=409",
		"FREQ=WEEKLY;INTERVAL=2;BYDAY=TU,SU;COUNT=137",
		"FREQ=MONTHLY",
		"FREQ=MONTHLY;BYDAY=1WE,-1FR",
		"FREQ=MONTHLY;INTERVAL=2;BYDAY=2SA;COUNT=20",
		"FREQ=MONTHLY;BYMONTHDAY=-1,15",
		"FREQ=YEARLY",
	}
	for _, rule := range rules {
		for _, from := range []time.Time{
			time.Date(2026, 10, 25, 0, 0, 0, 0, berlin), // the night the clocks go back
			time.Date(2026, 11, 2, 2, 30, 0, 0, berlin),
			time.Date(2026, 12, 6, 0, 0, 0, 0, berlin),
		} {
			t.Run(rule+" from "+from.Format("2006-01-02"), func(t *testing.T) {
				// Arrange: the whole series, walked through from DTSTART
				// (fewer than maxOccurrences dates), cut to the window.
				var want []string
				occs, _ := expandRRule(start, rule, ex, rruleWindow{from: start, to: to, loc: testLoc})
				for _, occ := range occs {
					if !occ.Before(from) {
						want = append(want, occ.Format(time.RFC3339))
					}
				}

				// Act
				var got []string
				occs, _ = expandRRule(start, rule, ex, rruleWindow{from: from, to: to, loc: testLoc})
				for _, occ := range occs {
					got = append(got, occ.Format(time.RFC3339))
				}

				// Assert
				if strings.Join(got, " ") != strings.Join(want, " ") {
					t.Errorf("got  %v\nwant %v", got, want)
				}
			})
		}
	}
}

func TestICalUnsupportedMonthlyRulesFallBack(t *testing.T) {
	t.Parallel()
	for _, rrule := range []string{
		"FREQ=MONTHLY;BYDAY=MO",     // no ordinal
		"FREQ=MONTHLY;BYDAY=1MO,TU", // one without ordinal
		"FREQ=MONTHLY;BYDAY=6MO",    // no sixth weekday
		"FREQ=MONTHLY;BYDAY=2SA;BYSETPOS=1",
		"FREQ=MONTHLY;BYDAY=2SA;BYMONTHDAY=15",
		"FREQ=MONTHLY;BYMONTHDAY=0",
		"FREQ=MONTHLY;BYMONTHDAY=32",
		"FREQ=YEARLY;BYDAY=2SA",
		"FREQ=DAILY;BYDAY=2SA",
		"FREQ=WEEKLY;BYMONTHDAY=15",
	} {
		t.Run(rrule, func(t *testing.T) {
			start := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
			got, _ := expandRRule(start, rrule, nil, rruleWindow{from: start, to: start.AddDate(1, 0, 0), loc: testLoc})
			if len(got) != 1 || !got[0].Equal(start) {
				t.Errorf("want only DTSTART, got %v", got)
			}
		})
	}
}

//nolint:funlen,gocognit // existing code over the size and complexity limits, reduced on its next change (#238)
func TestExpandRRuleMonthly(t *testing.T) {
	t.Parallel()
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	day := func(s string) time.Time {
		d, err := time.ParseInLocation("2006-01-02 15:04", s, berlin)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	tests := []struct {
		name  string
		start string // DTSTART
		rule  string
		ex    []string
		from  string // default: DTSTART
		to    string
		want  string // space-separated dates
	}{
		{"2nd Saturday", "2026-12-12 14:00", "FREQ=MONTHLY;BYDAY=2SA", nil, "", "2027-04-01",
			"2026-12-12 2027-01-09 2027-02-13 2027-03-13"},
		{"2nd and 4th Saturday", "2026-12-12 14:00", "FREQ=MONTHLY;BYDAY=2SA,4SA", nil, "", "2027-02-01",
			"2026-12-12 2026-12-26 2027-01-09 2027-01-23"},
		{"last Friday", "2026-12-25 19:00", "FREQ=MONTHLY;BYDAY=-1FR", nil, "", "2027-04-01",
			"2026-12-25 2027-01-29 2027-02-26 2027-03-26"},
		{"second to last Monday", "2026-12-21 19:00", "FREQ=MONTHLY;BYDAY=-2MO", nil, "", "2027-03-01",
			"2026-12-21 2027-01-18 2027-02-15"},
		{"1st and 3rd Wednesday, listed unsorted", "2026-12-02 19:00", "FREQ=MONTHLY;BYDAY=3WE,1WE", nil, "", "2027-02-01",
			"2026-12-02 2026-12-16 2027-01-06 2027-01-20"},
		{"5th Saturday skips months", "2026-10-31 10:00", "FREQ=MONTHLY;BYDAY=5SA", nil, "", "2027-08-01",
			"2026-10-31 2027-01-30 2027-05-29 2027-07-31"},
		{"BYMONTHDAY=15", "2026-12-15 10:00", "FREQ=MONTHLY;BYMONTHDAY=15", nil, "", "2027-03-01",
			"2026-12-15 2027-01-15 2027-02-15"},
		{"BYMONTHDAY=-1", "2026-12-31 10:00", "FREQ=MONTHLY;BYMONTHDAY=-1", nil, "", "2027-04-01",
			"2026-12-31 2027-01-31 2027-02-28 2027-03-31"},
		{"BYMONTHDAY=31 skips short months", "2026-12-31 10:00", "FREQ=MONTHLY;BYMONTHDAY=31", nil, "", "2027-06-01",
			"2026-12-31 2027-01-31 2027-03-31 2027-05-31"},
		{"BYMONTHDAY several, sorted", "2026-12-01 10:00", "FREQ=MONTHLY;BYMONTHDAY=20,-1,1", nil, "", "2027-01-01",
			"2026-12-01 2026-12-20 2026-12-31"},
		{"INTERVAL=2", "2026-12-12 14:00", "FREQ=MONTHLY;INTERVAL=2;BYDAY=2SA", nil, "", "2027-07-01",
			"2026-12-12 2027-02-13 2027-04-10 2027-06-12"},
		{"COUNT", "2026-12-12 14:00", "FREQ=MONTHLY;BYDAY=2SA;COUNT=3", nil, "", "2028-01-01",
			"2026-12-12 2027-01-09 2027-02-13"},
		{"COUNT with several days per month", "2026-12-02 14:00", "FREQ=MONTHLY;BYDAY=1WE,3WE;COUNT=3", nil, "", "2028-01-01",
			"2026-12-02 2026-12-16 2027-01-06"},
		{"UNTIL date is inclusive", "2026-12-12 14:00", "FREQ=MONTHLY;BYDAY=2SA;UNTIL=20270213", nil, "", "2028-01-01",
			"2026-12-12 2027-01-09 2027-02-13"},
		{"UNTIL before an occurrence", "2026-12-12 14:00", "FREQ=MONTHLY;BYDAY=2SA;UNTIL=20270212T235959", nil, "", "2028-01-01",
			"2026-12-12 2027-01-09"},
		{"EXDATE", "2026-12-12 14:00", "FREQ=MONTHLY;BYDAY=2SA", []string{"2027-01-09 14:00"}, "", "2027-03-01",
			"2026-12-12 2027-02-13"},
		{"window cuts the start", "2026-12-12 14:00", "FREQ=MONTHLY;BYDAY=2SA", nil, "2027-02-01 00:00", "2027-04-01",
			"2027-02-13 2027-03-13"},
		{"series from years ago", "2001-01-13 14:00", "FREQ=MONTHLY;BYDAY=2SA", nil, "2026-12-06 00:00", "2027-02-28",
			"2026-12-12 2027-01-09 2027-02-13"},
		{"series from years ago with COUNT ending in the window", "2020-01-13 14:00", "FREQ=MONTHLY;BYMONTHDAY=13;COUNT=84", nil, "2026-10-01 00:00", "2028-01-01",
			"2026-10-13 2026-11-13 2026-12-13"},
		{"DTSTART not matching: first occurrence is later", "2026-12-01 14:00", "FREQ=MONTHLY;BYDAY=2SA", nil, "", "2027-02-01",
			"2026-12-12 2027-01-09"},
		{"DTSTART not matching: earlier days of its month are dropped", "2026-12-20 14:00", "FREQ=MONTHLY;BYDAY=2SA,4SA", nil, "", "2027-01-20",
			"2026-12-26 2027-01-09"},
		{"DTSTART not matching does not count against COUNT", "2026-12-20 14:00", "FREQ=MONTHLY;BYDAY=2SA;COUNT=2", nil, "", "2028-01-01",
			"2027-01-09 2027-02-13"},
		{"DTSTART not matching with INTERVAL=2", "2026-12-20 14:00", "FREQ=MONTHLY;INTERVAL=2;BYMONTHDAY=1", nil, "", "2027-07-01",
			"2027-02-01 2027-04-01 2027-06-01"},
		{"DTSTART the same day later than the time of day", "2026-12-12 14:00", "FREQ=MONTHLY;BYDAY=2SA", nil, "2026-12-12 15:00", "2027-01-01",
			""},
		{"daylight saving time keeps the wall clock", "2027-03-13 14:00", "FREQ=MONTHLY;BYDAY=-1SU", nil, "", "2027-05-01",
			"2027-03-28 2027-04-25"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			start := day(tt.start)
			from := start
			if tt.from != "" {
				from = day(tt.from)
			}
			ex := map[int64]bool{}
			for _, e := range tt.ex {
				ex[day(e).Unix()] = true
			}

			// Act
			var got []string
			occs, _ := expandRRule(start, tt.rule, ex, rruleWindow{from: from, to: day(tt.to + " 00:00"), loc: testLoc})
			for _, occ := range occs {
				if occ.Hour() != start.Hour() || occ.Minute() != start.Minute() {
					t.Errorf("%s: time of day changed to %s", occ.Format("2006-01-02"), occ.Format("15:04"))
				}
				got = append(got, occ.Format("2006-01-02"))
			}

			// Assert
			if strings.Join(got, " ") != tt.want {
				t.Errorf("got  %v\nwant %v", got, tt.want)
			}
		})
	}
}

// An implausible INTERVAL must not keep the expansion running (the
// per-source timeout cannot stop a loop without I/O): the event keeps its
// first occurrence.
func TestParseICalRejectsImplausibleInterval(t *testing.T) {
	t.Parallel()
	from, to := icalWindow("2026-12-06", 90)
	for _, rule := range []string{
		"FREQ=DAILY;INTERVAL=9223372036854775807",
		"FREQ=WEEKLY;INTERVAL=9223372036854775807",
		"FREQ=WEEKLY;BYDAY=MO;INTERVAL=9223372036854775807",
		"FREQ=DAILY;INTERVAL=99999999999999999999",
		"FREQ=YEARLY;INTERVAL=1001",
	} {
		t.Run(rule, func(t *testing.T) {
			t.Parallel()
			// Arrange
			body := cal("BEGIN:VEVENT\r\nUID:x\r\nSUMMARY:Reihe\r\nDTSTART;TZID=Europe/Berlin:20261207T100000\r\nRRULE:" + rule + "\r\nEND:VEVENT\r\n")
			done := make(chan []model.Event, 1)

			// Act
			go func() {
				evs, _ := parseICal(body, config.Source{Name: "t"}, from, to, liveClock, 0, nil)
				done <- evs
			}()

			// Assert
			select {
			case evs := <-done:
				if len(evs) != 1 || evs[0].Date != "2026-12-07" {
					t.Errorf("got %d events, want only the first occurrence: %v", len(evs), evs)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("expansion does not finish")
			}
		})
	}
}
