package textclean

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCleanText(t *testing.T) {
	tests := []struct{ in, want string }{
		{"", ""},
		{"Plain title", "Plain title"},
		{"Bike the Line &#8211; 80 Jahre", "Bike the Line – 80 Jahre"},
		{"Lena Tietgen, Elke Cremer &#038; Ingeborg Robles", "Lena Tietgen, Elke Cremer & Ingeborg Robles"},
		{"Mus\u00adter\u00adstra\u00adße 15", "Musterstraße 15"},
		{"  <b>Fett</b>   und\n<i>kursiv</i> ", "Fett und kursiv"},
		{"Harald Naegeli  – Der Sprayer", "Harald Naegeli – Der Sprayer"},
		{"A B", "A B"},
	}
	for _, tt := range tests {
		if got := CleanText(tt.in); got != tt.want {
			t.Errorf("CleanText(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestCleanMultilineKeepsParagraphs(t *testing.T) {
	in := "<p class=\"p2\"><strong>16.10. – 29.11.26</strong></p>\n<div><b>Geräusche</b></div>\n<div></div>\n<div><i>Soundprojekt</i><br />\nzweite Zeile</div>"
	// Raw newlines in HTML are whitespace; <br> is a line break, block ends
	// are paragraph breaks.
	want := "16.10. – 29.11.26\n\nGeräusche\n\nSoundprojekt\nzweite Zeile"
	if got := CleanMultiline(in); got != want {
		t.Errorf("CleanMultiline =\n%q\nwant\n%q", got, want)
	}
}

func TestCleanMultilineTruncates(t *testing.T) {
	in := strings.Repeat("Wort ", 1000)
	got := CleanMultiline(in)
	if n := utf8.RuneCountInString(got); n > MaxDescriptionRunes+2 {
		t.Fatalf("length %d exceeds cap", n)
	}
	if !strings.HasSuffix(got, " …") {
		t.Errorf("truncated text should end with an ellipsis, got %q", got[len(got)-10:])
	}
}

func TestCleanTextDropsControlCharacters(t *testing.T) {
	// Arrange
	in := "Kon\x00zert\x1b[31m im\rPark\u0085heute&#13;&#27;!"

	// Act
	got := CleanText(in)

	// Assert
	if want := "Konzert[31m im Park heute !"; got != want {
		t.Errorf("CleanText(%q) = %q, want %q", in, got, want)
	}
}

func TestCleanMultilineTurnsBareCRIntoLineBreak(t *testing.T) {
	// Arrange
	in := "Eins\rZwei\r\nDrei Vier\x00\x07&#13;Fünf"

	// Act
	got := CleanMultiline(in)

	// Assert
	if want := "Eins\nZwei\nDrei\nVier\nFünf"; got != want {
		t.Errorf("CleanMultiline(%q) = %q, want %q", in, got, want)
	}
}

func TestSingleLineAndMultiLine(t *testing.T) {
	tests := []struct{ in, single, multi string }{
		{"", "", ""},
		{"Lesung <im> Hof", "Lesung <im> Hof", "Lesung <im> Hof"},
		{"a\r\nb", "a  b", "a\nb"},
		{"a\rX-INJECTED:1", "a X-INJECTED:1", "a\nX-INJECTED:1"},
		{"a\nb\tc", "a b c", "a\nb c"},
		{"a\x00b\x1bc\x7fd\u009fe", "abcde", "abcde"},
		{"a b c\u0085d", "a b c d", "a\nb\nc\nd"},
	}
	for _, tt := range tests {
		// Act
		single, multi := SingleLine(tt.in), MultiLine(tt.in)

		// Assert
		if single != tt.single {
			t.Errorf("SingleLine(%q) = %q, want %q", tt.in, single, tt.single)
		}
		if multi != tt.multi {
			t.Errorf("MultiLine(%q) = %q, want %q", tt.in, multi, tt.multi)
		}
	}
}

func TestSafeURLAndSafeLinkOrMailto(t *testing.T) {
	tests := []struct {
		in     string
		mailto bool
		want   string
	}{
		{"https://musterstadt.test/termin?id=1&x=ä#top", true, "https://musterstadt.test/termin?id=1&x=ä#top"},
		{"  http://musterstadt.test/a  ", false, "http://musterstadt.test/a"},
		{"HTTPS://Musterstadt.test/A", false, "HTTPS://Musterstadt.test/A"},
		{"mailto:info@musterstadt.test", true, "mailto:info@musterstadt.test"},
		{"mailto:info@musterstadt.test", false, ""},
		{"mailto:", true, ""},
		{"", true, ""},
		{"javascript:alert(1)", true, ""},
		{"JaVaScRiPt:alert(1)", true, ""},
		{"data:text/html;base64,PHNjcmlwdD4=", true, ""},
		{"vbscript:x", true, ""},
		{"file:///etc/passwd", true, ""},
		{"ftp://musterstadt.test/x", true, ""},
		{"//musterstadt.test/x", true, ""},
		{"/termine/1", true, ""},
		{"musterstadt.test/x", true, ""},
		{"https://", true, ""},
		{"https:musterstadt.test", true, ""},
		{"https://a.example/x\r\nX-INJECTED:1", true, ""},
		{"https://a.example/x\nX-INJECTED:1", true, ""},
		{"https://a.example/a b", true, ""},
		{"https://a.example/a\tb", true, ""},
		{"https://a.example/\x00", true, ""},
		{"https://a.example/ x", true, ""},
		{"java\tscript:alert(1)", true, ""},
		{"https://a.example/%zz", true, ""},
		{"https://user:pass@musterstadt.test/x", true, ""},
		{"https://termine.musterstadt.test@evil.example/", true, ""},
		{"http://user@musterstadt.test/", false, ""},
		{"https://:pass@musterstadt.test/", true, ""},
		{"https://@musterstadt.test/", true, ""},
		{"HTTPS://u:p@musterstadt.test/", false, ""},
		{"https://musterstadt.test/a@b", true, "https://musterstadt.test/a@b"},
		{"https://musterstadt.test/?u=a:b@c", true, "https://musterstadt.test/?u=a:b@c"},
		{"https://musterstadt.test/#x@y", true, "https://musterstadt.test/#x@y"},
	}
	for _, tt := range tests {
		// Act
		safe, name := SafeURL, "SafeURL"
		if tt.mailto {
			safe, name = SafeLinkOrMailto, "SafeLinkOrMailto"
		}
		got := safe(tt.in)

		// Assert
		if got != tt.want {
			t.Errorf("%s(%q) = %q, want %q", name, tt.in, got, tt.want)
		}
	}
}

func TestCleanTextLooksOnlyAtTheStartOfAHugeValue(t *testing.T) {
	// Arrange: 4 MiB, cut inside a two-byte character.
	huge := "ä" + strings.Repeat("xä", 2<<20)

	// Act
	single := CleanText(huge)
	multi := CleanMultiline(huge)

	// Assert
	if len(single) > maxRawFieldBytes || !utf8.ValidString(single) {
		t.Errorf("CleanText: %d bytes, valid UTF-8: %t", len(single), utf8.ValidString(single))
	}
	if n := utf8.RuneCountInString(multi); n > MaxDescriptionRunes+2 || !utf8.ValidString(multi) {
		t.Errorf("CleanMultiline: %d characters, valid UTF-8: %t", n, utf8.ValidString(multi))
	}
}
