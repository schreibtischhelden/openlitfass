package mapping

import (
	"encoding/json"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"openlitfass/backend/internal/model"
)

func item(t *testing.T, s string) interface{} {
	t.Helper()
	var v interface{}
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestTemplate(t *testing.T) {
	r := FieldRule{Template: "{venue.address}, {venue.zip} {venue.city}"}
	tests := []struct{ in, want string }{
		{`{"venue":{"address":"Musterstraße 15","zip":"99999","city":"Musterstadt"}}`, "Musterstraße 15, 99999 Musterstadt"},
		{`{"venue":{"address":"","zip":"99999","city":"Musterstadt"}}`, "99999 Musterstadt"},
		{`{"venue":{"address":"Musterstraße 15"}}`, "Musterstraße 15"},
		{`{"venue":[]}`, ""},
		{`{"venue":{"zip":99999,"city":"Musterstadt"}}`, "99999 Musterstadt"},
	}
	for _, tt := range tests {
		if got := r.resolveString(item(t, tt.in)); got != tt.want {
			t.Errorf("template on %s = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestRulesMarshalOmitsEmptyRules(t *testing.T) {
	m := Rules{
		Title: FieldRule{Path: "title"},
		Price: PriceRule{AmountPath: "p", UnknownIfMissing: new(true)},
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"title":{"path":"title"},"price":{"amountPath":"p","unknownIfMissing":true}}`
	if string(b) != want {
		t.Errorf("got %s\nwant %s", b, want)
	}
	var back Rules
	if err := json.Unmarshal(b, &back); err != nil || !reflect.DeepEqual(back, m) {
		t.Errorf("round trip mismatch: %+v (%v)", back, err)
	}
}

func TestBoolRuleEquals(t *testing.T) {
	r := BoolRule{Path: "status", Equals: "cancelled|canceled|abgesagt"}
	for in, want := range map[string]bool{
		`{"status":"Cancelled"}`: true,
		`{"status":"abgesagt"}`:  true,
		`{"status":"scheduled"}`: false,
		`{}`:                     false,
	} {
		if got := r.resolve(item(t, in)); got != want {
			t.Errorf("%s -> %v, want %v", in, got, want)
		}
	}
}

func TestStartGermanMonthsAndDateOnly(t *testing.T) {
	m := Rules{
		Title: FieldRule{Path: "t"},
		Start: FieldRule{Template: "{d} {m} {y} {s}", Format: "2 Jan 2006 15:04|2 Jan 2006"},
		End:   FieldRule{Template: "{d} {m} {y} {e}", Format: "2 Jan 2006 15:04|2 Jan 2006"},
	}
	tests := []struct{ in, date, start, end string }{
		{`{"t":"a","d":"20","m":"Nov.","y":"2026","s":"18:00","e":"20:00"}`, "2026-11-20", "18:00", "20:00"},
		{`{"t":"b","d":"3","m":"März","y":"2027","s":"9:30","e":""}`, "2027-03-03", "09:30", ""},
		{`{"t":"c","d":"1","m":"Dez","y":"2026","s":"","e":""}`, "2026-12-01", "", ""},                // all-day
		{`{"t":"d","d":"6","m":"Mai","y":"2027","s":"20:00","e":"19:00"}`, "2027-05-06", "20:00", ""}, // end before start ignored
		{`{"t":"e","d":"14","m":"Januar","y":"2027","s":"16:00","e":"17:30"}`, "2027-01-14", "16:00", "17:30"},
	}
	for _, tt := range tests {
		ev := BuildEvent(item(t, tt.in), &m, "s", testClock)
		if ev.Date != tt.date || ev.StartTime != tt.start || ev.EndTime != tt.end {
			t.Errorf("%s -> %s %q %q, want %s %q %q", tt.in, ev.Date, ev.StartTime, ev.EndTime, tt.date, tt.start, tt.end)
		}
	}
}

func TestShortMonthsLeaveWordsAlone(t *testing.T) {
	for in, want := range map[string]string{
		"Maifest am 1. Mai":        "Maifest am 1. May",
		"Marching band on March 1": "Marching band on Mar 1",
	} {
		if got := shortMonths(in); got != want {
			t.Errorf("%s -> %q, want %q", in, got, want)
		}
	}
}

func TestMonthNamesOfEitherLanguageAndLayout(t *testing.T) {
	for _, layout := range []string{"2. Jan 2006 3:04 pm", "2. January 2006 3:04 pm"} {
		for in, want := range map[string]string{
			"3. January 2027 7:00 pm":   "2027-01-03 19:00",
			"3. Januar 2027 7:00 pm":    "2027-01-03 19:00",
			"4. May 2027 11:30 am":      "2027-05-04 11:30",
			"5. Sept. 2027 7:00 pm":     "2027-09-05 19:00",
			"6. December 2027 12:00 pm": "2027-12-06 12:00",
			"7. Oct 2027 7:00 pm":       "2027-10-07 19:00",
		} {
			r := FieldRule{Path: "when", Format: layout}
			got, hasClock, ok := r.resolveTimeClock(map[string]interface{}{"when": in}, testClock)
			if !ok || !hasClock || got.Format("2006-01-02 15:04") != want {
				t.Errorf("%s with %s -> %v, %v, want %s", in, layout, got, ok, want)
			}
		}
	}
}

func TestTemplateFallback(t *testing.T) {
	r := FieldRule{Template: "{d} {beginn|einlass}"}
	for in, want := range map[string]string{
		`{"d":"1.2.","beginn":"20:00","einlass":"19:00"}`: "1.2. 20:00",
		`{"d":"1.2.","beginn":"","einlass":"19:00"}`:      "1.2. 19:00",
		`{"d":"1.2."}`: "1.2.",
	} {
		if got := r.resolveString(item(t, in)); got != want {
			t.Errorf("%s -> %q, want %q", in, got, want)
		}
	}
}

func TestInferYear(t *testing.T) {
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	for in, want := range map[string]string{
		"20.11.": "2026-11-20", // today
		"02.11.": "2026-11-02", // a few weeks back: still this year (dropped later as past)
		"12.10.": "2027-10-12", // more than a month back: next year
		"12.01.": "2027-01-12",
		"24.12.": "2026-12-24",
	} {
		p, _ := time.Parse("02.01.", in)
		if got := inferYear(p, now).Format("2006-01-02"); got != want {
			t.Errorf("%s -> %s, want %s", in, got, want)
		}
	}
}

func TestRegexValue(t *testing.T) {
	cases := []struct{ re, in, want string }{
		{`Beginn (?P<value>\d{2}:\d{2})`, "Einlass 18:00, Beginn 19:00", "19:00"},
		{`(\d+)\s*€|Eintritt (frei)`, "Eintritt frei", "frei"},
		{`(\d+)\s*€|Eintritt (frei)`, "ab 27 €", "27"},
		{`\d{2}:\d{2}`, "um 19:30", "19:30"},
		{`(x)`, "nichts", ""},
		// Parts from different places combined: date from the title, time
		// from the text; the time is optional.
		{`(?s)(\d{1,2}\.\d{1,2}\.\d{2,4}).*?\|(?:.*?(\d{1,2}(?::\d{2})?)\s*Uhr)?`, "21.11.26 jazz | <h4>20 Uhr, Aula</h4>", "21.11.26 20"},
		{`(?s)(\d{1,2}\.\d{1,2}\.\d{2,4}).*?\|(?:.*?(\d{1,2}(?::\d{2})?)\s*Uhr)?`, "21.11.26 jazz | ohne Zeit", "21.11.26"},
	}
	for _, c := range cases {
		if got := RegexValue(regexp.MustCompile(c.re), c.in); got != c.want {
			t.Errorf("RegexValue(%q, %q) = %q, want %q", c.re, c.in, got, c.want)
		}
	}
}

func TestPlaceRef(t *testing.T) {
	// Arrange
	m := &Rules{PlaceRef: FieldRule{Template: "beispielkino:{venue.id}"}}

	// Act
	ev := BuildEvent(item(t, `{"venue":{"id":42}}`), m, "beispielkino", testClock)

	// Assert
	if ev.Place != "beispielkino:42" {
		t.Errorf("place = %q", ev.Place)
	}
	if data, _ := json.Marshal(m); string(data) != `{"placeRef":{"template":"beispielkino:{venue.id}"}}` {
		t.Errorf("marshal = %s", data)
	}
}

func TestRulesAcceptJSONNumbers(t *testing.T) {
	v, err := DecodeJSON([]byte(`{"id":1234567,"price":12.5,"free":0,"zero":0,"kids":1}`))
	if err != nil {
		t.Fatal(err)
	}

	if got := (FieldRule{Path: "id"}).resolveString(v); got != "1234567" {
		t.Errorf("sourceId = %q, want 1234567", got)
	}
	if got := (FieldRule{Template: "ev-{id}"}).resolveString(v); got != "ev-1234567" {
		t.Errorf("template = %q, want ev-1234567", got)
	}
	if p := (PriceRule{AmountPath: "price"}).resolve(v); p.Free || p.Amount == nil || *p.Amount != 12.5 {
		t.Errorf("price 12.5 -> %+v", p)
	}
	if p := (PriceRule{AmountPath: "price", FreePath: "free"}).resolve(v); p.Free || p.Amount == nil || *p.Amount != 12.5 {
		t.Errorf("price 12.5 with free=0 -> %+v", p)
	}
	if p := (PriceRule{AmountPath: "zero"}).resolve(v); !p.Free {
		t.Errorf("price 0 should be free, got %+v", p)
	}
	if !(BoolRule{Path: "kids"}).resolve(v) || (BoolRule{Path: "zero"}).resolve(v) {
		t.Error("BoolRule: 1 should be true, 0 false")
	}
	if !(BoolRule{Path: "id", Equals: "1234567"}).resolve(v) {
		t.Error("BoolRule equals should match the plain integer")
	}
}

func TestLocationCoords(t *testing.T) {
	m := &Rules{
		LocationLat: FieldRule{Path: "geo.lat"},
		LocationLng: FieldRule{Path: "geo.lng"},
	}
	tests := []struct {
		name     string
		json     string
		lat, lng float64
		ok       bool
	}{
		{"numbers", `{"geo":{"lat":52.5534,"lng":13.4675}}`, 52.5534, 13.4675, true},
		{"strings", `{"geo":{"lat":" 52.5534 ","lng":"13.4675"}}`, 52.5534, 13.4675, true},
		{"integers and bounds", `{"geo":{"lat":-90,"lng":180}}`, -90, 180, true},
		{"lat out of range", `{"geo":{"lat":90.5,"lng":13.4}}`, 0, 0, false},
		{"lng out of range", `{"geo":{"lat":52.5,"lng":-180.1}}`, 0, 0, false},
		{"not a number", `{"geo":{"lat":"nördlich","lng":"13.4"}}`, 0, 0, false},
		{"decimal comma", `{"geo":{"lat":"52,5","lng":"13,4"}}`, 0, 0, false},
		{"hex float", `{"geo":{"lat":"0x1p4","lng":"13.4"}}`, 0, 0, false},
		{"overflow", `{"geo":{"lat":"1e400","lng":"13.4"}}`, 0, 0, false},
		{"NaN", `{"geo":{"lat":"NaN","lng":"13.4"}}`, 0, 0, false},
		{"placeholder 0,0", `{"geo":{"lat":0,"lng":0}}`, 0, 0, false},
		{"only lat", `{"geo":{"lat":52.5}}`, 0, 0, false},
		{"missing", `{}`, 0, 0, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			v, err := DecodeJSON([]byte(tc.json))
			if err != nil {
				t.Fatal(err)
			}

			// Act
			ev := BuildEvent(v, m, "src", testClock)

			// Assert
			gotOK := ev.Location.Lat != nil && ev.Location.Lng != nil
			if gotOK != tc.ok || (ev.Location.Lat == nil) != (ev.Location.Lng == nil) {
				t.Fatalf("lat=%v lng=%v, want ok=%v", ev.Location.Lat, ev.Location.Lng, tc.ok)
			}
			if tc.ok && (*ev.Location.Lat != tc.lat || *ev.Location.Lng != tc.lng) {
				t.Errorf("got %v,%v, want %v,%v", *ev.Location.Lat, *ev.Location.Lng, tc.lat, tc.lng)
			}
		})
	}
}

func TestLocationCoordsRegexAndMarshal(t *testing.T) {
	// Arrange
	m := &Rules{
		LocationLat: FieldRule{Path: "map", Regex: `q=(-?[\d.]+),`},
		LocationLng: FieldRule{Path: "map", Regex: `q=[-\d.]+,(-?[\d.]+)`},
	}
	if err := m.Compile(); err != nil {
		t.Fatal(err)
	}

	// Act
	ev := BuildEvent(item(t, `{"map":"https://maps.example/?q=52.55,13.46"}`), m, "src", testClock)
	data, err := json.Marshal(m)

	// Assert
	if ev.Location.Lat == nil || *ev.Location.Lat != 52.55 || ev.Location.Lng == nil || *ev.Location.Lng != 13.46 {
		t.Errorf("location = %+v", ev.Location)
	}
	want := `{"locationLat":{"path":"map","regex":"q=(-?[\\d.]+),"},"locationLng":{"path":"map","regex":"q=[-\\d.]+,(-?[\\d.]+)"}}`
	if err != nil || string(data) != want {
		t.Errorf("marshal = %s (%v)\nwant %s", data, err, want)
	}
}

func TestBuildEventStatusRules(t *testing.T) {
	// Arrange: buehne.test marks each card with data-status.
	m := Rules{
		Title:     FieldRule{Path: "t"},
		SoldOut:   BoolRule{Path: "status", Equals: "ausverkauft"},
		Postponed: BoolRule{Path: "status", Equals: "verschoben"},
	}
	tests := []struct {
		in                            string
		soldOut, postponed, cancelled bool
	}{
		{`{"t":"a","status":"ausverkauft"}`, true, false, false},
		{`{"t":"b","status":"tickets-verfuegbar"}`, false, false, false},
		{`{"t":"c","status":"verschoben"}`, false, true, true},
		{`{"t":"d"}`, false, false, false},
	}
	for _, tt := range tests {
		// Act
		ev := BuildEvent(item(t, tt.in), &m, "s", testClock)

		// Assert
		if ev.SoldOut != tt.soldOut || ev.Postponed != tt.postponed || ev.Cancelled != tt.cancelled {
			t.Errorf("%s -> soldOut=%v postponed=%v cancelled=%v, want %v %v %v",
				tt.in, ev.SoldOut, ev.Postponed, ev.Cancelled, tt.soldOut, tt.postponed, tt.cancelled)
		}
	}
}

func TestRulesMarshalStatusRules(t *testing.T) {
	m := Rules{
		SoldOut:   BoolRule{Path: "status", Equals: "ausverkauft"},
		Postponed: BoolRule{Path: "status", Equals: "verschoben"},
	}

	b, err := json.Marshal(m)

	if err != nil {
		t.Fatal(err)
	}
	want := `{"postponed":{"path":"status","equals":"verschoben"},"soldOut":{"path":"status","equals":"ausverkauft"}}`
	if string(b) != want {
		t.Errorf("got %s\nwant %s", b, want)
	}
	var back Rules
	if err := json.Unmarshal(b, &back); err != nil || !reflect.DeepEqual(back, m) {
		t.Errorf("round trip mismatch: %+v (%v)", back, err)
	}
}

func TestBuildEventDropsUnsafeURLs(t *testing.T) {
	// Arrange
	m := Rules{
		Title: FieldRule{Path: "title"},
		URL:   FieldRule{Path: "link"},
		Image: FieldRule{Path: "image"},
	}
	item := map[string]interface{}{
		"title": "Fest",
		"link":  "javascript:alert(1)",
		"image": "data:image/png;base64,AAAA",
	}

	// Act
	ev := BuildEvent(item, &m, "test", testClock)

	// Assert
	if ev.URL != "" || ev.Image != "" {
		t.Errorf("unsafe URLs kept: url %q, image %q", ev.URL, ev.Image)
	}
}

func TestCompileInvalidRegex(t *testing.T) {
	tests := map[string]struct {
		m    Rules
		want string
	}{
		"field":   {Rules{Title: FieldRule{Path: "t", Regex: "("}}, "mapping title: regex: "},
		"amount":  {Rules{Price: PriceRule{AmountPath: "p", AmountRegex: "("}}, "mapping price: amountRegex: "},
		"advance": {Rules{Price: PriceRule{AdvancePath: "p", AdvanceRegex: "("}}, "mapping price: advanceRegex: "},
		"door":    {Rules{Price: PriceRule{DoorPath: "p", DoorRegex: "("}}, "mapping price: doorRegex: "},
	}
	for name, tt := range tests {
		err := tt.m.Compile()
		if err == nil || !strings.Contains(err.Error(), tt.want) || !strings.Contains(err.Error(), "missing closing )") {
			t.Errorf("%s: Compile() = %v, want an error containing %q and the compile error", name, err, tt.want)
		}
	}
}

func TestCompileValidRegexNoMatchKeepsDefault(t *testing.T) {
	m := Rules{Category: FieldRule{Path: "c", Regex: `\d+`, Default: "Sonstiges"}}
	if err := m.Compile(); err != nil {
		t.Fatal(err)
	}
	if got := m.Category.resolveString(item(t, `{"c":"Konzert"}`)); got != "Sonstiges" {
		t.Errorf("got %q, want the default", got)
	}
}

// testClock is a fixed clock in the default zone.
var testClock = func() model.Clock {
	loc, err := model.LoadLocation(model.DefaultTimezone)
	if err != nil {
		panic(err)
	}
	return model.FixedClock(loc, time.Date(2026, 11, 20, 12, 0, 0, 0, loc))
}()
