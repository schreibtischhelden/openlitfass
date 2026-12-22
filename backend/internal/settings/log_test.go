package settings

import (
	"bytes"
	"strings"
	"testing"

	"openlitfass/backend/internal/instance"
)

func TestResolveSettingsLog(t *testing.T) {
	tests := []struct {
		name                  string
		flagFormat, flagLevel *string
		envFormat, envLevel   string
		file                  instance.Config
		want                  [4]string // format, its source, level, its source
		wantConflicts         int
	}{
		{"defaults", nil, nil, "", "", instance.Config{}, [4]string{"text", "default", "info", "default"}, 0},
		{"instance.json", nil, nil, "", "", instance.Config{LogFormat: "json", LogLevel: "debug"}, [4]string{"json", "instance.json logFormat", "debug", "instance.json logLevel"}, 0},
		{"variable beats instance.json, warned", nil, nil, "JSON", "Warn", instance.Config{LogFormat: "text", LogLevel: "warn"}, [4]string{"json", EnvLogFormat, "warn", EnvLogLevel}, 1},
		{"flag beats variable", ptr("text"), ptr("error"), "json", "debug", instance.Config{}, [4]string{"text", "-log-format", "error", "-log-level"}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			clearSettingsEnv(t)
			t.Setenv(EnvLogFormat, tt.envFormat)
			t.Setenv(EnvLogLevel, tt.envLevel)

			// Act
			s := mustResolve(t, tt.file, Flags{LogFormat: tt.flagFormat, LogLevel: tt.flagLevel})

			// Assert
			got := [4]string{s.LogFormat.Value, s.LogFormat.Source, s.LogLevel.Value, s.LogLevel.Source}
			if got != tt.want {
				t.Errorf("log settings = %q, want %q", got, tt.want)
			}
			if len(s.Conflicts) != tt.wantConflicts {
				t.Errorf("conflicts = %+v, want %d", s.Conflicts, tt.wantConflicts)
			}
		})
	}
}

func TestResolveSettingsLogRejectsInvalidValues(t *testing.T) {
	// Arrange
	clearSettingsEnv(t)
	t.Setenv(EnvLogFormat, "xml")
	t.Setenv(EnvLogLevel, "verbose")
	cfg := instance.Config{LogFormat: "yaml", LogLevel: "trace"}

	// Act
	_, err := ResolveSettings(cfg, Flags{LogFormat: ptr(""), LogLevel: ptr("loud")})

	// Assert
	if err == nil {
		t.Fatal("ResolveSettings accepted invalid log settings")
	}
	for _, want := range []string{`OL_LOG_FORMAT: invalid value "xml"`, `OL_LOG_LEVEL: invalid value "verbose"`, `instance.json logFormat: invalid value "yaml"`, `instance.json logLevel: invalid value "trace"`, `-log-format: invalid value ""`, `-log-level: invalid value "loud"`} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err, want)
		}
	}
}

func TestSettingsLoggerUsesFormatAndLevel(t *testing.T) {
	// Arrange
	clearSettingsEnv(t)
	s := mustResolve(t, instance.Config{LogFormat: "json", LogLevel: "warn"}, Flags{})
	var buf bytes.Buffer

	// Act
	l := s.Logger(&buf)
	l.Info("hidden")
	l.Warn("shown", "source", "kino")

	// Assert
	out := buf.String()
	if strings.Contains(out, "hidden") {
		t.Errorf("info line below level warn logged:\n%s", out)
	}
	if !strings.Contains(out, `"level":"WARN","msg":"shown","source":"kino"`) {
		t.Errorf("want a JSON warning line, got:\n%s", out)
	}
}

func TestEarlyLoggerIgnoresInvalidValues(t *testing.T) {
	// Arrange
	clearSettingsEnv(t)
	t.Setenv(EnvLogFormat, "json")
	t.Setenv(EnvLogLevel, "verbose")
	var buf bytes.Buffer

	// Act
	l := EarlyLogger(&buf, Flags{})
	l.Debug("hidden")
	l.Info("shown")

	// Assert
	out := buf.String()
	if strings.Contains(out, "hidden") || !strings.Contains(out, `"msg":"shown"`) {
		t.Errorf("want JSON at the default level info, got:\n%s", out)
	}
}
