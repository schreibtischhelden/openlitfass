package cli

import (
	"bytes"
	"flag"
	"io"
	"log/slog"
	"strings"
	"testing"

	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/settings"
)

func TestLogFlagsSetsOnlyGivenFlags(t *testing.T) {
	tests := []struct {
		args       []string
		wantFormat string // "" means nil
		wantLevel  string
	}{
		{nil, "", ""},
		{[]string{"-log-format", "json"}, "json", ""},
		{[]string{"-log-level=debug", "-log-format=text"}, "text", "debug"},
	}
	for _, tt := range tests {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			// Arrange
			fs := flag.NewFlagSet("demo", flag.ContinueOnError)
			set := LogFlags(fs)
			if done, code := Parse(fs, "Demo.", "demo", tt.args, io.Discard, io.Discard); done {
				t.Fatalf("Parse ended with code %d", code)
			}
			var f settings.Flags

			// Act
			set(&f)

			// Assert
			if got := deref(f.LogFormat); got != tt.wantFormat {
				t.Errorf("LogFormat = %q, want %q", got, tt.wantFormat)
			}
			if got := deref(f.LogLevel); got != tt.wantLevel {
				t.Errorf("LogLevel = %q, want %q", got, tt.wantLevel)
			}
		})
	}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func TestStartLoggingAndLogSettings(t *testing.T) {
	// Arrange
	t.Setenv(settings.EnvLogFormat, "json")
	t.Setenv(settings.EnvLogLevel, "")
	s, err := settings.ResolveSettings(instance.Config{LogFormat: "text"}, settings.Flags{})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	prev := slog.Default()
	t.Cleanup(func() { slog.SetDefault(prev) })

	// Act
	logger := StartLogging(s, &buf)
	logger.Info("ready")
	LogSettings(logger, s)

	// Assert
	out := buf.String()
	for _, want := range []string{
		`"level":"WARN","msg":"OL_ variable and instance.json differ","env":"OL_LOG_FORMAT"`,
		`"msg":"settings","effective":"`,
		`"msg":"ready"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log lacks %s:\n%s", want, out)
		}
	}
	if slog.Default() != logger {
		t.Error("StartLogging did not make its logger the default")
	}
}
