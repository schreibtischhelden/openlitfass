package sources

import (
	"strings"
	"testing"
	"time"
)

func TestParseDuration(t *testing.T) {
	t.Parallel()
	tests := map[string]time.Duration{
		"PT1H30M": 90 * time.Minute,
		"P1D":     24 * time.Hour,
		"P1W":     7 * 24 * time.Hour,
		"P1DT2H":  26 * time.Hour,
		"-PT15M":  -15 * time.Minute,
	}
	for in, want := range tests {
		if got, ok := parseDuration(in); !ok || got != want {
			t.Errorf("parseDuration(%q) = %v,%v want %v", in, got, ok, want)
		}
	}
}

func TestICalUnfoldModes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, in string
		want     []string
	}{
		{"RFC folding", "SUMMARY:Lange\r\n  Zeile\r\nUID:1\r\n", []string{"SUMMARY:Lange Zeile", "UID:1"}},
		{"LF only stays strict", "SUMMARY:Erste\nZweite: Zeile\n", []string{"SUMMARY:Erste", "Zweite: Zeile", ""}},
		{"bare LF before a property", "SUMMARY:Titel\nUID:1\r\nEND:VEVENT\r\n", []string{"SUMMARY:Titel", "UID:1", "END:VEVENT"}},
		{"bare LF before X- property", "SUMMARY:Titel\nX-FOO:1\r\nUID:2\r\n", []string{"SUMMARY:Titel", "X-FOO:1", "UID:2"}},
		{"URL-like continuation", "DESCRIPTION:Mehr unter\nhttps://example.org\r\nUID:1\r\n", []string{"DESCRIPTION:Mehr unter https://example.org", "UID:1"}},
		{"label-like continuation", "SUMMARY:Konzert\nSopran: Anna\r\nUID:1\r\n", []string{"SUMMARY:Konzert Sopran: Anna", "UID:1"}},
	}
	for _, tt := range tests {
		got := unfold(tt.in)
		if strings.Join(got, "|") != strings.Join(tt.want, "|") {
			t.Errorf("%s: unfold = %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestUnescapeText(t *testing.T) {
	t.Parallel()
	tests := map[string]string{
		`a\,b\;c\nd`: "a,b;c\nd",
		`\"Zitat\"`:  `"Zitat"`,
		`C:\\Pfad`:   `C:\Pfad`,
		`\\"`:        `\"`,
	}
	for in, want := range tests {
		if got := unescapeText(in); got != want {
			t.Errorf("unescapeText(%q) = %q, want %q", in, got, want)
		}
	}
}
