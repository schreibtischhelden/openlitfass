package textclean

import (
	"strings"
	"testing"
	"unicode"
)

func TestLogSafe(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{"plain text unchanged", "answered 500 Internal Server Error", "answered 500 Internal Server Error"},
		{"umlauts and backslash unchanged", `Prüfung C:\pfad`, `Prüfung C:\pfad`},
		{"empty", "", ""},
		{"line feed", "valid for evil.example\n2026/12/14 FAKE", `valid for evil.example\n2026/12/14 FAKE`},
		{"carriage return and escape", "500 Oops\x1b[31m\rFAKE", `500 Oops\x1b[31m\rFAKE`},
		{"tab and NUL", "a\tb\x00c", `a\tb\x00c`},
		{"DEL", "a\x7fb", `a\x7fb`},
		{"NEL", "a\u0085b", `a\u0085b`},
		{"line separator", "a\u2028b", `a\u2028b`},
		{"paragraph separator", "a\u2029b", `a\u2029b`},
		{"invalid UTF-8 unchanged", "a\xffb", "a\xffb"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			got := LogSafe(tt.in)

			// Assert
			if got != tt.want {
				t.Errorf("LogSafe(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestLogSafeLeavesNoControlCharacters(t *testing.T) {
	for r := rune(0); r <= 0x2fff; r++ {
		// Act
		got := LogSafe("a" + string(r) + "b")

		// Assert
		if strings.ContainsFunc(got, isLogBreaking) {
			t.Errorf("LogSafe(%q) = %q, still holds a control character or line separator", string(r), got)
		}
	}
}

// isLogBreaking reports the runes LogSafe must not let through.
func isLogBreaking(r rune) bool {
	return unicode.IsControl(r) || r == '\u2028' || r == '\u2029'
}
