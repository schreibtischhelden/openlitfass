package places

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseHours(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want []HoursRule
	}{
		{"Mo-Fr 10:00-18:00", []HoursRule{{Days: []int{0, 1, 2, 3, 4}, Times: []Span{{600, 1080}}}}},
		{"24/7", []HoursRule{{Times: []Span{{0, 1440}}}}},
		{"Mo-Su 09:00-17:00", []HoursRule{{Times: []Span{{540, 1020}}}}},
		{"Fr-Mo 22:00-02:00", []HoursRule{{Days: []int{0, 4, 5, 6}, Times: []Span{{1320, 1560}}}}},
		{"Sa,Su,PH 09:00-12:00,13:00-16:00", []HoursRule{{Days: []int{5, 6}, PH: true, Times: []Span{{540, 720}, {780, 960}}}}},
		{"PH off", []HoursRule{{PH: true, Off: true}}},
		{"Mo closed", []HoursRule{{Days: []int{0}, Off: true}}},
		{"Apr-Sep Mo-Fr 09:00-17:30", []HoursRule{{Dates: []DateRange{{From: 401, To: 930}}, Days: []int{0, 1, 2, 3, 4}, Times: []Span{{540, 1050}}}}},
		{"Oct-Mar Sa 10:00-14:00", []HoursRule{{Dates: []DateRange{{From: 1001, To: 331}}, Days: []int{5}, Times: []Span{{600, 840}}}}},
		{"Dec 24-26 off", []HoursRule{{Dates: []DateRange{{From: 1224, To: 1226}}, Off: true}}},
		{"Dec 24-Jan 02 off", []HoursRule{{Dates: []DateRange{{From: 1224, To: 102}}, Off: true}}},
		{"Jan,Jul-Aug off", []HoursRule{{Dates: []DateRange{{From: 101, To: 131}, {From: 701, To: 831}}, Off: true}}},
		{"2026 Dec 31 10:00-14:00", []HoursRule{{Dates: []DateRange{{Year: 2026, From: 1231, To: 1231}}, Times: []Span{{600, 840}}}}},
		{"2026 Dec 24-2027 Jan 02 off", []HoursRule{{Dates: []DateRange{{Year: 2026, From: 1224, To: 102}}, Off: true}}},
		{`"nach Vereinbarung"`, []HoursRule{{Unknown: true, Comment: "nach Vereinbarung"}}},
		{`Mo-Fr 10:00-12:00 "nur mit Anmeldung"`, []HoursRule{{Days: []int{0, 1, 2, 3, 4}, Times: []Span{{600, 720}}, Comment: "nur mit Anmeldung"}}},
		{"Mo unknown", []HoursRule{{Days: []int{0}, Unknown: true}}},
		{"Mo-Fr 10:00-18:00, Sa 10:00-14:00", []HoursRule{
			{Days: []int{0, 1, 2, 3, 4}, Times: []Span{{600, 1080}}},
			{Days: []int{5}, Times: []Span{{600, 840}}, Additional: true}}},
		{"mo–fr 10:00-24:00;", []HoursRule{{Days: []int{0, 1, 2, 3, 4}, Times: []Span{{600, 1440}}}}},
		{"Su", []HoursRule{{Days: []int{6}}}},
	} {
		got, err := ParseHours(tc.in)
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
		_, err := ParseHours(in)
		if err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("%q: got %v, want an error with %q", in, err, msg)
		}
	}
}

func TestHoursViewWeek(t *testing.T) {
	rules, err := ParseHours("Mo-Fr 10:00-18:00; We 10:00-13:00, We 14:00-20:00; Sa 22:00-02:00; PH off")
	if err != nil {
		t.Fatal(err)
	}
	got := HoursView(rules)
	want := []HoursPeriod{{Rows: []HoursRow{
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
	rules, err := ParseHours("Apr-Sep Mo-Fr 09:00-17:30; Oct-Mar Mo-Fr 09:00-16:30; Sa,Su,PH 09:00-16:00; Dec 24-26 off; 2026 Dec 31 10:00-14:00")
	if err != nil {
		t.Fatal(err)
	}
	got := HoursView(rules)
	want := []HoursPeriod{
		{Title: "April–September", Dates: []DateRange{{From: 401, To: 930}}, Rows: []HoursRow{
			{Days: "Mo–Fr", Times: "9:00–17:30 Uhr"}, {Days: "Sa, So", Times: "9:00–16:00 Uhr"}, {Days: "Feiertage", Times: "9:00–16:00 Uhr"}}},
		{Title: "Oktober–März", Dates: []DateRange{{From: 1001, To: 331}}, Rows: []HoursRow{
			{Days: "Mo–Fr", Times: "9:00–16:30 Uhr"}, {Days: "Sa, So", Times: "9:00–16:00 Uhr"}, {Days: "Feiertage", Times: "9:00–16:00 Uhr"}}},
		{Title: "24.–26. Dezember", Dates: []DateRange{{From: 1224, To: 1226}}, Rows: []HoursRow{{Times: "geschlossen"}}},
		{Title: "31. Dezember 2026", Dates: []DateRange{{Year: 2026, From: 1231, To: 1231}}, Rows: []HoursRow{{Times: "10:00–14:00 Uhr"}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestHoursViewDaily(t *testing.T) {
	for in, want := range map[string]HoursRow{
		"24/7":                {Days: "täglich", Times: "ganztägig geöffnet"},
		"10:00-20:00":         {Days: "täglich", Times: "10:00–20:00 Uhr"},
		`"nach Vereinbarung"`: {Times: "nach Vereinbarung"},
	} {
		rules, err := ParseHours(in)
		if err != nil {
			t.Fatal(err)
		}
		if got := HoursView(rules); len(got) != 1 || !reflect.DeepEqual(got[0].Rows, []HoursRow{want}) {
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
		rules, err := ParseHours(in)
		if err != nil {
			t.Fatal(err)
		}
		if got := SchemaOpeningHours(rules); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestLoadHours(t *testing.T) {
	types := `"types":[{"name":"Park","icon":["M0 0"]}]`
	f, err := Load(write(t, `{`+types+`,"publicHolidays":"feiertage","places":[{"id":"a","name":"x","type":"Park","hours":"Mo-Fr 10:00-18:00; PH off","hoursView":[{"rows":[]}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	p := f.Places[0]
	if len(p.HoursRules) != 2 || len(p.HoursView) != 1 || p.HoursView[0].Rows[0].Days != "Mo–Fr" {
		t.Errorf("hours not parsed: %+v", p)
	}
	for name, body := range map[string]string{
		"bad hours":           `{` + types + `,"places":[{"id":"a","name":"x","type":"Park","hours":"Mo-Fr 9-18"}]}`,
		"PH without holidays": `{` + types + `,"places":[{"id":"a","name":"x","type":"Park","hours":"PH off"}]}`,
	} {
		if _, err := Load(write(t, body)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func FuzzParseHours(f *testing.F) {
	for _, s := range []string{"Mo-Fr 10:00-18:00", "Apr-Sep Mo-Fr 09:00-17:30; PH off", "2026 Dec 24-2027 Jan 02 off",
		`Mo 10:00-12:00, Tu 14:00-16:00 "x"`, "24/7", "Dec 24-26 off"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		rules, err := ParseHours(s)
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
		HoursView(rules)
	})
}
