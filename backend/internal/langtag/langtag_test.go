package langtag

import "testing"

func TestParse(t *testing.T) {
	for in, want := range map[string]string{"de": "de", " de-AT ": "de-AT", "zh-Hant-TW": "zh-Hant-TW", "": "", "german": "", "de_AT": "", `de" x="`: ""} {
		got, err := Parse(in)
		if got != want || (err != nil) != (want == "") {
			t.Errorf("Parse(%q) = %q, %v, want %q", in, got, err, want)
		}
	}
}

func TestSameIgnoresTheRegion(t *testing.T) {
	if !Same("de-AT", "DE") || Same("de", "en") || Same("", "de") {
		t.Error("only the primary subtag counts")
	}
}
