package model

import "testing"

func TestNormalizeTitle(t *testing.T) {
	for in, want := range map[string]string{
		`„Langsam Langsam!" – oder die Schnecke`:                  "langsam langsam oder die schnecke",
		"Sommerkonzert - Das Original aus Übersee [AUSVERKAUFT!]": "sommerkonzert das original aus uebersee",
		"RUDELSINGEN – das Original aus Muenster":                 "rudelsingen das original aus muenster",
		"Straßenfest (Kinder 3-6)":                                "strassenfest kinder 3 6",
	} {
		if got := NormalizeTitle(in); got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
}
