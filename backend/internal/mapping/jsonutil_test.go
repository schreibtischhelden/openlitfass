package mapping

import "testing"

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
