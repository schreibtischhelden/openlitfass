package mapping

import "testing"

// A non-finite amount is no amount: unknown, never "free" by itself and never
// a value events.json cannot hold (#367).
func TestPriceNonFinite(t *testing.T) { //nolint:funlen // one table, one row per case
	const regex = `Eintritt: (\S+)`
	const unknown = "free=false amount=- advance=- door=-"
	const free = "free=true amount=- advance=- door=-"

	single := PriceRule{AmountPath: "p"}
	singleRegex := PriceRule{AmountPath: "p", AmountRegex: regex}
	singleFree := PriceRule{AmountPath: "p", FreePath: "f"}
	labelled := PriceRule{AdvancePath: "a", DoorPath: "p"}
	labelledRegex := PriceRule{DoorPath: "p", DoorRegex: regex}

	tests := []struct {
		name string
		rule PriceRule
		in   string
		want string
	}{
		{"number token 1e999", single, `{"p":1e999}`, unknown},
		{"number token -1e999", single, `{"p":-1e999}`, unknown},
		{"NaN", single, `{"p":"NaN"}`, unknown},
		{"Inf", single, `{"p":"Inf"}`, unknown},
		{"-Inf", single, `{"p":"-Inf"}`, unknown},
		{"+Infinity", single, `{"p":"+Infinity"}`, unknown},
		{"overflowing text", single, `{"p":"1e999"}`, unknown},
		{"freePath true", singleFree, `{"p":"NaN","f":true}`, free},
		{"freePath false", singleFree, `{"p":"NaN","f":false}`, unknown},
		{"regex NaN", singleRegex, `{"p":"Eintritt: NaN"}`, unknown},
		{"regex Inf", singleRegex, `{"p":"Eintritt: Inf"}`, unknown},
		{"regex overflow", singleRegex, `{"p":"Eintritt: 1e999"}`, unknown},
		{"door NaN", labelled, `{"p":"NaN"}`, unknown},
		{"door token 1e999", labelled, `{"p":1e999}`, unknown},
		{"door regex Inf", labelledRegex, `{"p":"Eintritt: Inf"}`, unknown},
		{"door NaN, advance valid", labelled, `{"a":5,"p":"NaN"}`, "free=false amount=- advance=5 door=-"},
		{"door NaN, advance 0", labelled, `{"a":0,"p":"NaN"}`, free},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			item, err := DecodeJSON([]byte(tt.in))
			if err != nil {
				t.Fatal(err)
			}

			// Act
			got := priceString(compilePrice(t, tt.rule).resolve(item))

			// Assert
			if got != tt.want {
				t.Errorf("price = %s, want %s", got, tt.want)
			}
		})
	}
}

// Coordinates already drop as a pair when one of them is not finite.
func TestCoordsNonFinite(t *testing.T) {
	for _, in := range []string{
		`{"lat":"NaN","lng":13.4}`, `{"lat":52.5,"lng":"Inf"}`, `{"lat":"-Infinity","lng":13.4}`,
		`{"lat":1e999,"lng":13.4}`, `{"lat":52.5,"lng":-1e999}`,
	} {
		t.Run(in, func(t *testing.T) {
			// Arrange
			v, err := DecodeJSON([]byte(in))
			if err != nil {
				t.Fatal(err)
			}

			// Act
			lat, lng, ok := resolveCoords(v, FieldRule{Path: "lat"}, FieldRule{Path: "lng"})

			// Assert
			if ok {
				t.Errorf("coordinates = %v, %v, want none", lat, lng)
			}
		})
	}
}
