package model

import (
	"strings"
	"testing"
)

func TestUsableID(t *testing.T) {
	for id, want := range map[string]bool{
		"a":                            true,
		"Konzert_im-Hof-2":             true,
		"yoga@2026-12-24":              true,
		"a" + strings.Repeat("b", 150): true,
		"a" + strings.Repeat("b", 151): false,
		"":                             false,
		"-a":                           false,
		"_a":                           false,
		"../a":                         false,
		"a/b":                          false,
		"a.html":                       false,
		"a@2026-12-4":                  false,
		"a@2026-12-24x":                false,
		"a\n":                          false,
		"ä":                            false,
	} {
		if got := UsableID(id); got != want {
			t.Errorf("UsableID(%q) = %v, want %v", id, got, want)
		}
	}
}
