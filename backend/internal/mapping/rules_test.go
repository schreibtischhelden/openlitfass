package mapping

import (
	"encoding/json"
	"regexp"
	"testing"
	"time"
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
		{`{"venue":{"address":"Caligariplatz 1","zip":"13086","city":"Berlin"}}`, "Caligariplatz 1, 13086 Berlin"},
		{`{"venue":{"address":"","zip":"13086","city":"Berlin"}}`, "13086 Berlin"},
		{`{"venue":{"address":"Caligariplatz 1"}}`, "Caligariplatz 1"},
		{`{"venue":[]}`, ""},
		{`{"venue":{"zip":13086,"city":"Berlin"}}`, "13086 Berlin"},
	}
	for _, tt := range tests {
		if got := r.resolveString(item(t, tt.in)); got != tt.want {
			t.Errorf("template on %s = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestPriceUnknownIfMissing(t *testing.T) {
	r := PriceRule{AmountPath: "cost.values.0", UnknownIfMissing: true}

	if p := r.resolve(item(t, `{"cost":{"values":[]}}`)); p.Free || p.Amount != nil {
		t.Errorf("missing price should be unknown, got %+v", p)
	}
	if p := r.resolve(item(t, `{"cost":{"values":["0"]}}`)); !p.Free {
		t.Errorf("0 should be free, got %+v", p)
	}
	if p := r.resolve(item(t, `{"cost":{"values":["7","9"]}}`)); p.Free || p.Amount == nil || *p.Amount != 7 {
		t.Errorf("7 should be 7 €, got %+v", p)
	}

	// Default behaviour unchanged: missing = kostenlos.
	if p := (PriceRule{AmountPath: "cost.values.0"}).resolve(item(t, `{}`)); !p.Free {
		t.Errorf("without unknownIfMissing, missing should stay free, got %+v", p)
	}
}

func TestSourceMappingMarshalOmitsEmptyRules(t *testing.T) {
	m := SourceMapping{
		Title: FieldRule{Path: "title"},
		Price: PriceRule{AmountPath: "p", UnknownIfMissing: true},
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"title":{"path":"title"},"price":{"amountPath":"p","unknownIfMissing":true}}`
	if string(b) != want {
		t.Errorf("got %s\nwant %s", b, want)
	}
	var back SourceMapping
	if err := json.Unmarshal(b, &back); err != nil || back != m {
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
	m := SourceMapping{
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
		ev := BuildEvent(item(t, tt.in), &m, "s", time.Now())
		if ev.Date != tt.date || ev.StartTime != tt.start || ev.EndTime != tt.end {
			t.Errorf("%s -> %s %q %q, want %s %q %q", tt.in, ev.Date, ev.StartTime, ev.EndTime, tt.date, tt.start, tt.end)
		}
	}
}

func TestGermanMonthsLeaveWordsAlone(t *testing.T) {
	if got := germanMonthsToEnglish("Maifest am 1. Mai"); got != "Maifest am 1. May" {
		t.Errorf("got %q", got)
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

func TestPriceDecimalComma(t *testing.T) {
	r := PriceRule{AmountPath: "p", UnknownIfMissing: true}
	if p := r.resolve(item(t, `{"p":"19,62"}`)); p.Free || p.Amount == nil || *p.Amount != 19.62 {
		t.Errorf("19,62 -> %+v", p)
	}
	if p := r.resolve(item(t, `{"p":"frei"}`)); !p.Free {
		t.Errorf("a non-number like 'frei' should count as 0 = free, got %+v", p)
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

func TestPriceAmountRegex(t *testing.T) {
	r := PriceRule{AmountPath: "text", AmountRegex: `(?i)eintritt\W{0,3}(frei)|(\d+(?:,\d+)?)\s*€`, UnknownIfMissing: true}
	cases := []struct {
		text    string
		free    bool
		amount  float64
		unknown bool
	}{
		{"<p>Eintritt frei</p>", true, 0, false},
		{"Tickets 12,50 € an der Abendkasse", false, 12.5, false},
		{"Eintritt 10-15 Euro", false, 0, true},
	}
	for _, c := range cases {
		p := r.resolve(item(t, `{"text":"`+c.text+`"}`))
		switch {
		case c.unknown:
			if p.Free || p.Amount != nil {
				t.Errorf("%q: want unknown, got %+v", c.text, p)
			}
		case c.free:
			if !p.Free {
				t.Errorf("%q: want free, got %+v", c.text, p)
			}
		default:
			if p.Amount == nil || *p.Amount != c.amount {
				t.Errorf("%q: want %v, got %+v", c.text, c.amount, p)
			}
		}
	}
}

func TestPlaceRef(t *testing.T) {
	// Arrange
	m := &SourceMapping{PlaceRef: FieldRule{Template: "brotfabrik:{venue.id}"}}

	// Act
	ev := BuildEvent(item(t, `{"venue":{"id":42}}`), m, "brotfabrik", time.Now())

	// Assert
	if ev.Place != "brotfabrik:42" {
		t.Errorf("place = %q", ev.Place)
	}
	if data, _ := json.Marshal(m); string(data) != `{"placeRef":{"template":"brotfabrik:{venue.id}"}}` {
		t.Errorf("marshal = %s", data)
	}
}

func TestDecodeJSONKeepsNumbers(t *testing.T) {
	v, err := DecodeJSON([]byte(`{"id":1234567,"big":9007199254740993,"price":12.5,"neg":-3,"on":1,"off":0}`))
	if err != nil {
		t.Fatal(err)
	}

	strs := map[string]string{"id": "1234567", "big": "9007199254740993", "price": "12.5", "neg": "-3"}
	for path, want := range strs {
		if got := String(v, path); got != want {
			t.Errorf("String(%s) = %q, want %q", path, got, want)
		}
	}
	floats := map[string]float64{"id": 1234567, "price": 12.5, "neg": -3}
	for path, want := range floats {
		if got := Float(v, path); got != want {
			t.Errorf("Float(%s) = %v, want %v", path, got, want)
		}
	}
	if !Bool(v, "on") || Bool(v, "off") || !Bool(v, "neg") {
		t.Errorf("Bool: on=%v off=%v neg=%v, want true false true", Bool(v, "on"), Bool(v, "off"), Bool(v, "neg"))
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

func TestDecodeJSONRejectsTrailingData(t *testing.T) {
	for _, in := range []string{`{"a":1} x`, `{"a":1}{}`, `{"a":`, ``} {
		if _, err := DecodeJSON([]byte(in)); err == nil {
			t.Errorf("DecodeJSON(%q) should fail", in)
		}
	}
	if _, err := DecodeJSON([]byte(" [1, 2]\n")); err != nil {
		t.Errorf("surrounding whitespace should be fine: %v", err)
	}
}

func TestLocationCoords(t *testing.T) {
	m := &SourceMapping{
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
			ev := BuildEvent(v, m, "src", time.Now())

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
	m := &SourceMapping{
		LocationLat: FieldRule{Path: "map", Regex: `q=(-?[\d.]+),`},
		LocationLng: FieldRule{Path: "map", Regex: `q=[-\d.]+,(-?[\d.]+)`},
	}

	// Act
	ev := BuildEvent(item(t, `{"map":"https://maps.example/?q=52.55,13.46"}`), m, "src", time.Now())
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
	// Arrange: peteredel.de marks each card with data-status.
	m := SourceMapping{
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
		ev := BuildEvent(item(t, tt.in), &m, "s", time.Now())

		// Assert
		if ev.SoldOut != tt.soldOut || ev.Postponed != tt.postponed || ev.Cancelled != tt.cancelled {
			t.Errorf("%s -> soldOut=%v postponed=%v cancelled=%v, want %v %v %v",
				tt.in, ev.SoldOut, ev.Postponed, ev.Cancelled, tt.soldOut, tt.postponed, tt.cancelled)
		}
	}
}

func TestSourceMappingMarshalStatusRules(t *testing.T) {
	m := SourceMapping{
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
	var back SourceMapping
	if err := json.Unmarshal(b, &back); err != nil || back != m {
		t.Errorf("round trip mismatch: %+v (%v)", back, err)
	}
}

func TestBuildEventDropsUnsafeURLs(t *testing.T) {
	// Arrange
	m := SourceMapping{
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
	ev := BuildEvent(item, &m, "test", time.Now())

	// Assert
	if ev.URL != "" || ev.Image != "" {
		t.Errorf("unsafe URLs kept: url %q, image %q", ev.URL, ev.Image)
	}
}
