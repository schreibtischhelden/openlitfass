package mapping

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestCleanText(t *testing.T) {
	tests := []struct{ in, want string }{
		{"", ""},
		{"Plain title", "Plain title"},
		{"Bike the Line &#8211; 80 Jahre", "Bike the Line – 80 Jahre"},
		{"Lena Tietgen, Elke Cremer &#038; Ingeborg Robles", "Lena Tietgen, Elke Cremer & Ingeborg Robles"},
		{"Cali\u00adga\u00adri\u00adplatz 1", "Caligariplatz 1"},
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

func TestSafeURL(t *testing.T) {
	tests := []struct {
		in     string
		mailto bool
		want   string
	}{
		{"https://example.org/termin?id=1&x=ä#top", true, "https://example.org/termin?id=1&x=ä#top"},
		{"  http://example.org/a  ", false, "http://example.org/a"},
		{"HTTPS://Example.org/A", false, "HTTPS://Example.org/A"},
		{"mailto:info@example.org", true, "mailto:info@example.org"},
		{"mailto:info@example.org", false, ""},
		{"mailto:", true, ""},
		{"", true, ""},
		{"javascript:alert(1)", true, ""},
		{"JaVaScRiPt:alert(1)", true, ""},
		{"data:text/html;base64,PHNjcmlwdD4=", true, ""},
		{"vbscript:x", true, ""},
		{"file:///etc/passwd", true, ""},
		{"ftp://example.org/x", true, ""},
		{"//example.org/x", true, ""},
		{"/termine/1", true, ""},
		{"example.org/x", true, ""},
		{"https://", true, ""},
		{"https:example.org", true, ""},
		{"https://a.example/x\r\nX-INJECTED:1", true, ""},
		{"https://a.example/x\nX-INJECTED:1", true, ""},
		{"https://a.example/a b", true, ""},
		{"https://a.example/a\tb", true, ""},
		{"https://a.example/\x00", true, ""},
		{"https://a.example/ x", true, ""},
		{"java\tscript:alert(1)", true, ""},
		{"https://a.example/%zz", true, ""},
		{"https://user:pass@example.org/x", true, ""},
		{"https://weissens.ee@evil.example/", true, ""},
		{"http://user@example.org/", false, ""},
		{"https://:pass@example.org/", true, ""},
		{"https://@example.org/", true, ""},
		{"HTTPS://u:p@example.org/", false, ""},
		{"https://example.org/a@b", true, "https://example.org/a@b"},
		{"https://example.org/?u=a:b@c", true, "https://example.org/?u=a:b@c"},
		{"https://example.org/#x@y", true, "https://example.org/#x@y"},
	}
	for _, tt := range tests {
		// Act
		got := SafeURL(tt.in, tt.mailto)

		// Assert
		if got != tt.want {
			t.Errorf("SafeURL(%q, %v) = %q, want %q", tt.in, tt.mailto, got, tt.want)
		}
	}
}

func TestBuildEventDropsUnsafeURLs(t *testing.T) {
	// Arrange
	m := SourceMapping{
		Title: FieldRule{Path: "title"},
		URL:   FieldRule{Path: "link"},
		Image: FieldRule{Path: "image"},
	}
	item := map[string]interface{}{
		"title": "Fest",
		"link":  "javascript:alert(1)",
		"image": "data:image/png;base64,AAAA",
	}

	// Act
	ev := BuildEvent(item, &m, "test", time.Now())

	// Assert
	if ev.URL != "" || ev.Image != "" {
		t.Errorf("unsafe URLs kept: url %q, image %q", ev.URL, ev.Image)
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
