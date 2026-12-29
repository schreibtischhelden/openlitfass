package mapping

import "testing"

// The two shapes of a price rule follow the same freePath rules: true wins
// over everything, any other value means "not free", which without a price is
// unknown, and an unresolved path says nothing.
func TestPriceFreePath(t *testing.T) { //nolint:funlen // one table, one row per case
	const regex = `(?i)(frei)|(\d+)\s*€`
	const unknown = "free=false amount=- advance=- door=-"
	const free = "free=true amount=- advance=- door=-"
	const amount = "free=false amount=12 advance=- door=-"
	const door = "free=false amount=- advance=- door=12"

	single := PriceRule{AmountPath: "p", FreePath: "f", UnknownIfMissing: new(false)}
	singleRegex := PriceRule{AmountPath: "p", AmountRegex: regex, FreePath: "f", UnknownIfMissing: new(false)}
	singleUnknown := PriceRule{AmountPath: "p", FreePath: "f", UnknownIfMissing: new(true)}
	singleRegexUnknown := PriceRule{AmountPath: "p", AmountRegex: regex, FreePath: "f", UnknownIfMissing: new(true)}
	noAmountPath := PriceRule{FreePath: "f", UnknownIfMissing: new(false)}
	labelled := PriceRule{DoorPath: "p", FreePath: "f", UnknownIfMissing: new(false)}
	labelledRegex := PriceRule{DoorPath: "p", DoorRegex: regex, FreePath: "f", UnknownIfMissing: new(false)}
	labelledUnknown := PriceRule{DoorPath: "p", FreePath: "f", UnknownIfMissing: new(true)}

	tests := []struct {
		name string
		rule PriceRule
		in   string
		want string
	}{
		// freePath true.
		{"true, amount", single, `{"p":12,"f":true}`, free},
		{"true, no amount", single, `{"f":true}`, free},
		{"true, no amount, unknownIfMissing", singleUnknown, `{"f":true}`, free},
		{"true, regex amount", singleRegex, `{"p":"12 €","f":true}`, free},
		{"true, regex without match, unknownIfMissing", singleRegexUnknown, `{"p":"Spende","f":true}`, free},
		{"true, no amountPath", noAmountPath, `{"f":true}`, free},
		{"true as text", single, `{"p":12,"f":"true"}`, free},
		{"true as number", single, `{"p":12,"f":1}`, free},
		{"true, labelled price", labelled, `{"p":12,"f":true}`, free},

		// freePath false.
		{"false, amount", single, `{"p":12,"f":false}`, amount},
		{"false, regex amount", singleRegex, `{"p":"12 €","f":false}`, amount},
		{"false, no amount", single, `{"f":false}`, unknown},
		{"false, no amount, unknownIfMissing", singleUnknown, `{"f":false}`, unknown},
		{"false, amount 0", single, `{"p":0,"f":false}`, unknown},
		{"false, unparsable amount", single, `{"p":"Spende","f":false}`, unknown},
		{"false, regex frei", singleRegex, `{"p":"frei","f":false}`, unknown},
		{"false, regex without match", singleRegex, `{"p":"Spende","f":false}`, unknown},
		{"false, no amountPath", noAmountPath, `{"f":false}`, unknown},
		{"false, labelled price", labelled, `{"p":12,"f":false}`, door},
		{"false, labelled without price", labelled, `{"f":false}`, unknown},
		{"false, labelled 0", labelled, `{"p":0,"f":false}`, unknown},
		{"false, labelled regex frei", labelledRegex, `{"p":"frei","f":false}`, unknown},

		// A value that is not a Boolean counts as "not free".
		{"not a Boolean, amount", single, `{"p":12,"f":"vielleicht"}`, amount},
		{"not a Boolean, no amount", single, `{"f":"vielleicht"}`, unknown},
		{"not a Boolean, labelled without price", labelled, `{"f":""}`, unknown},

		// freePath does not resolve: as if it were not configured.
		{"unresolved, amount", single, `{"p":12}`, amount},
		{"unresolved, no amount", single, `{}`, free},
		{"unresolved, amount 0", single, `{"p":0}`, free},
		{"unresolved, unparsable amount", single, `{"p":"Spende"}`, free},
		{"unresolved, no amount, unknownIfMissing", singleUnknown, `{}`, unknown},
		{"unresolved, regex without match", singleRegex, `{"p":"Spende"}`, free},
		{"unresolved, regex without match, unknownIfMissing", singleRegexUnknown, `{"p":"Spende"}`, unknown},
		{"null, no amount", single, `{"f":null}`, free},
		{"unresolved, no amountPath", noAmountPath, `{}`, free},
		{"unresolved, labelled price", labelled, `{"p":12}`, door},
		{"unresolved, labelled without price", labelled, `{}`, free},
		{"unresolved, labelled without price, unknownIfMissing", labelledUnknown, `{}`, unknown},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			got := compilePrice(t, tt.rule).resolve(item(t, tt.in))

			// Assert
			if s := priceString(got); s != tt.want {
				t.Errorf("got %s, want %s", s, tt.want)
			}
		})
	}
}
