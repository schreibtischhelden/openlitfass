package mapping

import (
	"encoding/json"
	"strconv"
	"testing"

	"openlitfass/backend/internal/model"
)

// priceString renders a model.Price for comparisons in tests.
func priceString(p model.Price) string {
	f := func(v *float64) string {
		if v == nil {
			return "-"
		}
		return strconv.FormatFloat(*v, 'f', -1, 64)
	}
	return "free=" + strconv.FormatBool(p.Free) + " amount=" + f(p.Amount) + " advance=" + f(p.Advance) + " door=" + f(p.Door)
}

func TestPriceLabelled(t *testing.T) {
	tests := []struct {
		name string
		rule PriceRule
		in   string
		want string
	}{
		{"advance and door", PriceRule{AdvancePath: "vvk", DoorPath: "ak"}, `{"vvk":11.34,"ak":15}`, "free=false amount=- advance=11.34 door=15"},
		{"only advance", PriceRule{AdvancePath: "vvk", DoorPath: "ak", UnknownIfMissing: new(true)}, `{"vvk":"11,34"}`, "free=false amount=- advance=11.34 door=-"},
		{"only door", PriceRule{AdvancePath: "vvk", DoorPath: "ak", UnknownIfMissing: new(true)}, `{"ak":"15"}`, "free=false amount=- advance=- door=15"},
		{"door 0 next to advance is ignored", PriceRule{AdvancePath: "vvk", DoorPath: "ak"}, `{"vvk":11.34,"ak":0}`, "free=false amount=- advance=11.34 door=-"},
		{"advance 0 next to door is ignored", PriceRule{AdvancePath: "vvk", DoorPath: "ak"}, `{"vvk":0,"ak":8}`, "free=false amount=- advance=- door=8"},
		{"all 0 is free", PriceRule{AdvancePath: "vvk", DoorPath: "ak", UnknownIfMissing: new(true)}, `{"vvk":0,"ak":"0,00"}`, "free=true amount=- advance=- door=-"},
		{"missing with unknownIfMissing", PriceRule{AdvancePath: "vvk", DoorPath: "ak", UnknownIfMissing: new(true)}, `{}`, "free=false amount=- advance=- door=-"},
		{"missing with unknownIfMissing false", PriceRule{AdvancePath: "vvk", UnknownIfMissing: new(false)}, `{}`, "free=true amount=- advance=- door=-"},
		{"missing by default", PriceRule{AdvancePath: "vvk"}, `{}`, "free=false amount=- advance=- door=-"},
		{"text is not a price", PriceRule{AdvancePath: "vvk", UnknownIfMissing: new(true)}, `{"vvk":"Ausverkauft"}`, "free=false amount=- advance=- door=-"},
		{"infinity is not a price", PriceRule{AdvancePath: "vvk", UnknownIfMissing: new(true)}, `{"vvk":"Inf"}`, "free=false amount=- advance=- door=-"},
		{"hex is not a price", PriceRule{AdvancePath: "vvk", UnknownIfMissing: new(true)}, `{"vvk":"0x1p4"}`, "free=false amount=- advance=- door=-"},
		{"free path wins", PriceRule{AdvancePath: "vvk", FreePath: "free"}, `{"vvk":5,"free":true}`, "free=true amount=- advance=- door=-"},
		{"free path false without price", PriceRule{AdvancePath: "vvk", FreePath: "free"}, `{"vvk":0,"free":false}`, "free=false amount=- advance=- door=-"},
		{"free path missing, regex frei", PriceRule{DoorPath: "t", DoorRegex: `(?i)eintritt\W{0,3}(frei)`, FreePath: "free", UnknownIfMissing: new(true)}, `{"t":"Eintritt frei"}`, "free=true amount=- advance=- door=-"},
		{"labelled wins over amount", PriceRule{AmountPath: "p", AdvancePath: "vvk"}, `{"p":9,"vvk":11}`, "free=false amount=- advance=11 door=-"},
		{
			"regex (venue with box office price 0)",
			PriceRule{AdvancePath: "vvk", AdvanceRegex: `(\d+(?:[.,]\d+)?)`, DoorPath: "ak", DoorRegex: `(\d+(?:[.,]\d+)?)`, UnknownIfMissing: new(true)},
			`{"vvk":"11.34 €","ak":"0.00 €"}`,
			"free=false amount=- advance=11.34 door=-",
		},
		{"regex frei", PriceRule{DoorPath: "t", DoorRegex: `(?i)eintritt\W{0,3}(frei)|(\d+)\s*€`, UnknownIfMissing: new(true)}, `{"t":"Eintritt: frei"}`, "free=true amount=- advance=- door=-"},
		{"regex without match", PriceRule{DoorPath: "t", DoorRegex: `(\d+)\s*€`, UnknownIfMissing: new(true)}, `{"t":"Eintritt auf Spende"}`, "free=false amount=- advance=- door=-"},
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

func TestPriceMixesKinds(t *testing.T) {
	tests := []struct {
		rule PriceRule
		want bool
	}{
		{PriceRule{AmountPath: "p"}, false},
		{PriceRule{AdvancePath: "v", DoorPath: "d"}, false},
		{PriceRule{AmountPath: "p", DoorPath: "d"}, true},
		{PriceRule{AmountPath: "p", AdvancePath: "v"}, true},
	}
	for _, tt := range tests {
		if got := tt.rule.MixesKinds(); got != tt.want {
			t.Errorf("%+v: MixesKinds = %v, want %v", tt.rule, got, tt.want)
		}
	}
}

func TestPriceRuleMarshalKeepsLabelledPaths(t *testing.T) {
	// Arrange
	m := Rules{Price: PriceRule{AdvancePath: "vvk", DoorRegex: `(\d+)`, DoorPath: "ak"}}

	// Act
	b, err := m.MarshalJSON()

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	want := `{"price":{"advancePath":"vvk","doorPath":"ak","doorRegex":"(\\d+)"}}`
	if string(b) != want {
		t.Errorf("got %s, want %s", b, want)
	}
}

func TestPriceUnknownIfMissing(t *testing.T) {
	r := PriceRule{AmountPath: "cost.values.0", UnknownIfMissing: new(true)}

	if p := r.resolve(item(t, `{"cost":{"values":[]}}`)); p.Free || p.Amount != nil {
		t.Errorf("missing price should be unknown, got %+v", p)
	}
	if p := r.resolve(item(t, `{"cost":{"values":["0"]}}`)); !p.Free {
		t.Errorf("0 should be free, got %+v", p)
	}
	if p := r.resolve(item(t, `{"cost":{"values":["7","9"]}}`)); p.Free || p.Amount == nil || *p.Amount != 7 {
		t.Errorf("7 should be 7 €, got %+v", p)
	}

}

func TestPriceDefaultIsUnknown(t *testing.T) {
	for name, tc := range map[string]struct {
		rule PriceRule
		in   string
		free bool
	}{
		"no price mapping":       {PriceRule{}, `{"cost":5}`, false},
		"missing value":          {PriceRule{AmountPath: "cost"}, `{}`, false},
		"text is not a price":    {PriceRule{AmountPath: "cost"}, `{"cost":"Ausverkauft"}`, false},
		"amount 0":               {PriceRule{AmountPath: "cost"}, `{"cost":0}`, true},
		"opt-out, no mapping":    {PriceRule{UnknownIfMissing: new(false)}, `{}`, true},
		"opt-out, missing value": {PriceRule{AmountPath: "cost", UnknownIfMissing: new(false)}, `{}`, true},
	} {
		if p := tc.rule.resolve(item(t, tc.in)); p.Free != tc.free || p.Amount != nil {
			t.Errorf("%s: got %+v, want free=%v", name, p, tc.free)
		}
	}
}

func TestPriceDecimalComma(t *testing.T) {
	r := PriceRule{AmountPath: "p", UnknownIfMissing: new(true)}
	if p := r.resolve(item(t, `{"p":"19,62"}`)); p.Free || p.Amount == nil || *p.Amount != 19.62 {
		t.Errorf("19,62 -> %+v", p)
	}
	if p := r.resolve(item(t, `{"p":"frei"}`)); p.Free || p.Amount != nil {
		t.Errorf("a non-number without amountRegex should be unknown, got %+v", p)
	}
}

func TestPriceAmountRegex(t *testing.T) {
	r := compilePrice(t, PriceRule{AmountPath: "text", AmountRegex: `(?i)eintritt\W{0,3}(frei)|(\d+(?:,\d+)?)\s*€`, UnknownIfMissing: new(true)})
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

// compilePrice compiles the regexes of r like Rules.Compile does.
func compilePrice(t *testing.T, r PriceRule) PriceRule {
	t.Helper()
	m := Rules{Price: r}
	if err := m.Compile(); err != nil {
		t.Fatal(err)
	}
	return m.Price
}

// The explicit opt-out must survive the rewrite of a source file.
func TestPriceRuleMarshalKeepsOptOut(t *testing.T) {
	b, err := json.Marshal(Rules{Price: PriceRule{UnknownIfMissing: new(false)}})
	if err != nil || string(b) != `{"price":{"unknownIfMissing":false}}` {
		t.Errorf("got %s, %v", b, err)
	}
}
