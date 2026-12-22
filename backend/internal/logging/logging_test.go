package logging

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestParseFormatAndLevel(t *testing.T) {
	tests := []struct {
		in      string
		parse   func(string) (string, error)
		want    string
		wantErr bool
	}{
		{"text", ParseFormat, FormatText, false},
		{" JSON ", ParseFormat, FormatJSON, false},
		{"xml", ParseFormat, "", true},
		{"", ParseFormat, "", true},
		{"Debug", ParseLevel, LevelDebug, false},
		{"warn", ParseLevel, LevelWarn, false},
		{"warning", ParseLevel, "", true},
		{"", ParseLevel, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			// Act
			got, err := tt.parse(tt.in)

			// Assert
			if got != tt.want || (err != nil) != tt.wantErr {
				t.Errorf("parse(%q) = %q, %v; want %q, error %t", tt.in, got, err, tt.want, tt.wantErr)
			}
		})
	}
}

func TestNewWritesFormatAndDropsLowerLevels(t *testing.T) {
	tests := []struct {
		format, level string
		want          string
	}{
		{FormatText, LevelInfo, `level=INFO msg="source fetched" source=kino events=3` + "\n"},
		{FormatJSON, LevelInfo, `"level":"INFO","msg":"source fetched","source":"kino","events":3}` + "\n"},
		{FormatText, LevelWarn, ""},
	}
	for _, tt := range tests {
		t.Run(tt.format+"/"+tt.level, func(t *testing.T) {
			// Arrange
			var buf bytes.Buffer
			l := New(&buf, tt.format, tt.level)

			// Act
			l.Debug("detail")
			l.Info("source fetched", "source", "kino", "events", 3)

			// Assert
			if got := buf.String(); !strings.HasSuffix(got, tt.want) || strings.Contains(got, "detail") || (tt.want == "" && got != "") {
				t.Errorf("log = %q, want a line ending in %q", got, tt.want)
			}
		})
	}
}

func TestTextAndErrEscapeAndCutText(t *testing.T) {
	// Arrange
	var buf bytes.Buffer
	l := New(&buf, FormatText, LevelInfo)
	long := strings.Repeat("ä", MaxTextLen)

	// Act
	l.Warn("robots.txt not usable", Text("reason", "answered 500 Oops\x1b[31m\rFAKE\nlevel=ERROR"), Err(errors.New(long)), Err(nil))

	// Assert
	out := buf.String()
	if strings.Count(out, "\n") != 1 || strings.ContainsAny(strings.TrimSuffix(out, "\n"), "\x1b\r\n") {
		t.Fatalf("log line holds raw control characters: %q", out)
	}
	if !strings.Contains(out, `reason="answered 500 Oops�[31m�FAKE�level=ERROR"`) {
		t.Errorf("log = %q, want control characters replaced", out)
	}
	_, errText, _ := strings.Cut(out, "err=")
	if !strings.HasSuffix(strings.TrimSpace(errText), `…`) || len(errText) > MaxTextLen+10 || !utf8.ValidString(errText) {
		t.Errorf("err = %q, want it cut to %d bytes at a rune boundary", errText, MaxTextLen)
	}
}

func TestOrDiscard(t *testing.T) {
	// Arrange
	var buf bytes.Buffer
	l := New(&buf, FormatText, LevelInfo)

	// Act
	OrDiscard(nil).Error("dropped")
	OrDiscard(l).Info("kept")

	// Assert
	if out := buf.String(); !strings.Contains(out, "kept") || strings.Contains(out, "dropped") {
		t.Errorf("log = %q", out)
	}
}
