package openinghours

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"openlitfass/backend/internal/i18n"
)

func TestParseHours(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want []Rule
	}{
		{"Mo-Fr 10:00-18:00", []Rule{{Days: []int{0, 1, 2, 3, 4}, Times: []Span{{600, 1080}}}}},
		{"24/7", []Rule{{Times: []Span{{0, 1440}}}}},
		{"Mo-Su 09:00-17:00", []Rule{{Times: []Span{{540, 1020}}}}},
		{"Fr-Mo 22:00-02:00", []Rule{{Days: []int{0, 4, 5, 6}, Times: []Span{{1320, 1560}}}}},
		{"Sa,Su,PH 09:00-12:00,13:00-16:00", []Rule{{Days: []int{5, 6}, PH: true, Times: []Span{{540, 720}, {780, 960}}}}},
		{"PH off", []Rule{{PH: true, Off: true}}},
		{"Mo closed", []Rule{{Days: []int{0}, Off: true}}},
		{"Apr-Sep Mo-Fr 09:00-17:30", []Rule{{Dates: []DateRange{{From: 401, To: 930}}, Days: []int{0, 1, 2, 3, 4}, Times: []Span{{540, 1050}}}}},
		{"Oct-Mar Sa 10:00-14:00", []Rule{{Dates: []DateRange{{From: 1001, To: 331}}, Days: []int{5}, Times: []Span{{600, 840}}}}},
		{"Dec 24-26 off", []Rule{{Dates: []DateRange{{From: 1224, To: 1226}}, Off: true}}},
		{"Dec 24-Jan 02 off", []Rule{{Dates: []DateRange{{From: 1224, To: 102}}, Off: true}}},
		{"Jan,Jul-Aug off", []Rule{{Dates: []DateRange{{From: 101, To: 131}, {From: 701, To: 831}}, Off: true}}},
		{"2026 Dec 31 10:00-14:00", []Rule{{Dates: []DateRange{{Year: 2026, From: 1231, To: 1231}}, Times: []Span{{600, 840}}}}},
		{"2026 Dec 24-2027 Jan 02 off", []Rule{{Dates: []DateRange{{Year: 2026, From: 1224, To: 102}}, Off: true}}},
		{`"nach Vereinbarung"`, []Rule{{Unknown: true, Comment: "nach Vereinbarung"}}},
		{`Mo-Fr 10:00-12:00 "nur mit Anmeldung"`, []Rule{{Days: []int{0, 1, 2, 3, 4}, Times: []Span{{600, 720}}, Comment: "nur mit Anmeldung"}}},
		{"Mo unknown", []Rule{{Days: []int{0}, Unknown: true}}},
		{"Mo-Fr 10:00-18:00, Sa 10:00-14:00", []Rule{
			{Days: []int{0, 1, 2, 3, 4}, Times: []Span{{600, 1080}}},
			{Days: []int{5}, Times: []Span{{600, 840}}, Additional: true}}},
		{"mo–fr 10:00-24:00;", []Rule{{Days: []int{0, 1, 2, 3, 4}, Times: []Span{{600, 1440}}}}},
		{"Su", []Rule{{Days: []int{6}}}},
	} {
		got, err := Parse(tc.in)
		if err != nil {
			t.Errorf("%q: %v", tc.in, err)
			continue
		}
		for i := range got {
			got[i].text = ""
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q:\n got %+v\nwant %+v", tc.in, got, tc.want)
		}
	}
}

func TestParseHoursRejects(t *testing.T) {
	for in, msg := range map[string]string{
		"":                             "no rules",
		"Mo-Fr 10:00-18:00 Uhr":        `unexpected "Uhr"`,
		"Mo-Fr 9-18":                   "unexpected",
		"Mo-Fr 25:00-26:00":            "invalid time",
		"Mo-Fr 10:60-11:00":            "invalid time",
		"Mo 24:00-02:00":               "24:00",
		"SH off":                       "school holidays",
		"Mo-Fr sunrise-sunset":         "sunrise",
		"Su[1] 10:00-12:00":            "n-th weekday",
		"Mo 10:00+":                    "open ends",
		"Mo 10:00-12:00 || Tu off":     "fallback",
		"week 01-10 Mo 10:00-12:00":    "week numbers",
		"2026 10:00-12:00":             "year must be followed",
		"2026 Jan-2028 Feb off":        "year ranges",
		"2026 Jan 05-2027 Jan 10":      "year ranges",
		"Feb 30 off":                   "invalid day",
		"Dec 26-24 off":                "backwards",
		`Mo "unclosed`:                 "closing quote",
		"Mo-":                          "weekday expected",
		"Mo 10:00-12:00,":              "nothing after",
		strings.Repeat("Mo off;", 400): "longer than",
	} {
		_, err := Parse(in)
		if err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("%q: got %v, want an error with %q", in, err, msg)
		}
	}
}

// german are the texts of the shipped catalogue.
var german = func() *i18n.Catalogue {
	texts, err := i18n.Load(filepath.Join("..", "..", "..", "web"), "de")
	if err != nil {
		panic(err)
	}
	return texts
}()

func TestHoursViewWeek(t *testing.T) {
	rules, err := Parse("Mo-Fr 10:00-18:00; We 10:00-13:00, We 14:00-20:00; Sa 22:00-02:00; PH off")
	if err != nil {
		t.Fatal(err)
	}
	got := View(rules, german)
	want := []Period{{Rows: []Row{
		{Days: "Mo, Di", Times: "10:00–18:00 Uhr"},
		{Days: "Mi", Times: "10:00–13:00, 14:00–20:00 Uhr"},
		{Days: "Do, Fr", Times: "10:00–18:00 Uhr"},
		{Days: "Sa", Times: "22:00–2:00 Uhr"},
		{Days: "So", Times: "geschlossen"},
		{Days: "Feiertage", Times: "geschlossen"},
	}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestHoursViewSeasonsAndExceptions(t *testing.T) {
	rules, err := Parse("Apr-Sep Mo-Fr 09:00-17:30; Oct-Mar Mo-Fr 09:00-16:30; Sa,Su,PH 09:00-16:00; Dec 24-26 off; 2026 Dec 31 10:00-14:00")
	if err != nil {
		t.Fatal(err)
	}
	got := View(rules, german)
	want := []Period{
		{Title: "April–September", Dates: []DateRange{{From: 401, To: 930}}, Rows: []Row{
			{Days: "Mo–Fr", Times: "9:00–17:30 Uhr"}, {Days: "Sa, So", Times: "9:00–16:00 Uhr"}, {Days: "Feiertage", Times: "9:00–16:00 Uhr"}}},
		{Title: "Oktober–März", Dates: []DateRange{{From: 1001, To: 331}}, Rows: []Row{
			{Days: "Mo–Fr", Times: "9:00–16:30 Uhr"}, {Days: "Sa, So", Times: "9:00–16:00 Uhr"}, {Days: "Feiertage", Times: "9:00–16:00 Uhr"}}},
		{Title: "24.–26. Dezember", Dates: []DateRange{{From: 1224, To: 1226}}, Rows: []Row{{Times: "geschlossen"}}},
		{Title: "31. Dezember 2026", Dates: []DateRange{{Year: 2026, From: 1231, To: 1231}}, Rows: []Row{{Times: "10:00–14:00 Uhr"}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestHoursViewDaily(t *testing.T) {
	for in, want := range map[string]Row{
		"24/7":                {Days: "täglich", Times: "ganztägig geöffnet"},
		"10:00-20:00":         {Days: "täglich", Times: "10:00–20:00 Uhr"},
		`"nach Vereinbarung"`: {Times: "nach Vereinbarung"},
	} {
		rules, err := Parse(in)
		if err != nil {
			t.Fatal(err)
		}
		if got := View(rules, german); len(got) != 1 || !reflect.DeepEqual(got[0].Rows, []Row{want}) {
			t.Errorf("%q: got %+v, want %+v", in, got, want)
		}
	}
}

func TestSchemaOpeningHours(t *testing.T) {
	for in, want := range map[string][]string{
		"Mo-Fr 10:00-18:00; Sa 10:00-14:00": {"Mo-Fr 10:00-18:00", "Sa 10:00-14:00"},
		"24/7":                              {"Mo-Su"},
		"Mo-Fr 10:00-18:00; PH off":         nil,
		"Apr-Sep Mo-Fr 10:00-18:00":         nil,
	} {
		rules, err := Parse(in)
		if err != nil {
			t.Fatal(err)
		}
		if got := Schema(rules); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

//nolint:gocognit // accepted: over the size or complexity limit, split when next changed
func FuzzParseHours(f *testing.F) {
	for _, s := range []string{"Mo-Fr 10:00-18:00", "Apr-Sep Mo-Fr 09:00-17:30; PH off", "2026 Dec 24-2027 Jan 02 off",
		`Mo 10:00-12:00, Tu 14:00-16:00 "x"`, "24/7", "Dec 24-26 off"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		rules, err := Parse(s)
		if err != nil {
			return
		}
		for _, r := range rules {
			for _, sp := range r.Times {
				if sp.Start < 0 || sp.Start >= 1440 || sp.End <= sp.Start || sp.End > 2880 {
					t.Fatalf("%q: bad span %+v", s, sp)
				}
			}
			for _, d := range r.Days {
				if d < 0 || d > 6 {
					t.Fatalf("%q: bad day %d", s, d)
				}
			}
		}
		View(rules, german)
	})
}

func TestHoursViewInEnglish(t *testing.T) {
	// Arrange
	english, err := i18n.Load(filepath.Join("..", "..", "..", "web"), "en")
	if err != nil {
		t.Fatal(err)
	}
	rules, err := Parse("Mo-Fr 10:00-18:00; Sa 22:00-02:00; PH off; Dec 24-26 off; 2026 Dec 31 10:00-14:00")
	if err != nil {
		t.Fatal(err)
	}

	// Act
	got := View(rules, english)

	// Assert
	want := []Period{
		{Rows: []Row{
			{Days: "Mon–Fri", Times: "10:00–18:00"},
			{Days: "Sat", Times: "22:00–2:00"},
			{Days: "Sun", Times: "closed"},
			{Days: "Public holidays", Times: "closed"},
		}},
		{Title: "24–26 December", Dates: []DateRange{{From: 1224, To: 1226}}, Rows: []Row{{Times: "closed"}}},
		{Title: "31 December 2026", Dates: []DateRange{{Year: 2026, From: 1231, To: 1231}}, Rows: []Row{{Times: "10:00–14:00"}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}
