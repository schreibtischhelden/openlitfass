package commands

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"openlitfass/backend/internal/settings"
)

func TestSelectCommand(t *testing.T) {
	tests := []struct {
		name     string
		argv     []string
		wantName string
		wantArgs []string
	}{
		{"called by name", []string{"fetch", "."}, "fetch", []string{"."}},
		{"called by path", []string{"/usr/local/bin/build-site", "-out", "public", "."}, "build-site", []string{"-out", "public", "."}},
		{"called by Windows name", []string{"serve.exe"}, "serve", nil},
		{"subcommand", []string{"/usr/local/bin/openlitfass", "serve", "/instance"}, "serve", []string{"/instance"}},
		{"the name wins over the argument", []string{"serve", "fetch"}, "serve", []string{"fetch"}},
		{"unknown command", []string{"openlitfass", "nope"}, "nope", nil},
		{"no command", []string{"openlitfass"}, "", nil},
		{"empty argv", nil, "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			name, args := selectCommand(tt.argv)
			if name != tt.wantName || !slices.Equal(args, tt.wantArgs) {
				t.Errorf("selectCommand(%q) = %q, %q, want %q, %q", tt.argv, name, args, tt.wantName, tt.wantArgs)
			}
		})
	}
}

func TestMainOutputAndExitCode(t *testing.T) {
	// Arrange
	missing := filepath.Join(t.TempDir(), "missing")
	invalid := t.TempDir()
	if err := os.WriteFile(filepath.Join(invalid, "instance.json"), []byte(`{"schemaVersion": "0.16.0", "nme": "x"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	web := t.TempDir()
	example := filepath.Join("..", "..", "..", "example-instance")
	version := settings.VersionString()

	tests := []struct {
		name                   string
		argv                   []string
		wantCode               int
		wantStdout, wantStderr string // substrings; "" means no output
	}{
		{"help", []string{"openlitfass", "-h"}, 0, "openlitfass COMMAND", ""},
		{"version", []string{"openlitfass", "--version"}, 0, version, ""},
		{"no command", []string{"openlitfass"}, 2, "", "no command given"},
		{"unknown command", []string{"openlitfass", "nope"}, 2, "", "unknown command: nope"},
		{"fetch by name", []string{"fetch", "-h"}, 0, "  fetch [-log-format", ""},
		{"fetch as subcommand", []string{"openlitfass", "fetch", "-h"}, 0, "  fetch [-log-format", ""},
		{"build-site by name", []string{"build-site", "-h"}, 0, "  build-site [-web", ""},
		{"build-site as subcommand", []string{"openlitfass", "build-site", "-h"}, 0, "  build-site [-web", ""},
		{"serve by name", []string{"serve", "-h"}, 0, "  serve [-addr", ""},
		{"serve as subcommand", []string{"openlitfass", "serve", "-h"}, 0, "  serve [-addr", ""},
		{"version of a command", []string{"serve", "-version"}, 0, version, ""},
		{"bad flag", []string{"fetch", "-nope"}, 2, "", "-nope"},
		{"missing instance", []string{"fetch", missing}, 1, "", "instance not loaded"},
		{"unknown field in instance.json", []string{"build-site", "-web", web, invalid}, 2, "", "instance not loaded"},
		{"missing web directory", []string{"serve", "-web", missing, invalid}, 2, "", "invalid settings:"},
		{"option after the directory", []string{"openlitfass", "fetch", missing, "-h"}, 2, "", `unexpected argument "-h"`},
		{"bad listen address", []string{"serve", "-web", web, "-addr", "8080", example}, 2, "", `-addr: invalid value "8080"`},
		{"bad metrics address", []string{"serve", "-web", web, "-metrics-addr", "9090", example}, 2, "", `-metrics-addr: invalid value "9090"`},
		{"bad health address", []string{"serve", "-web", web, "-health-addr", "localhost", example}, 2, "", `-health-addr: invalid value "localhost"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer

			// Act
			code := Main(tt.argv, &stdout, &stderr)

			// Assert
			if code != tt.wantCode {
				t.Errorf("exit code %d, want %d", code, tt.wantCode)
			}
			checkOutput(t, "stdout", stdout.String(), tt.wantStdout)
			checkOutput(t, "stderr", stderr.String(), tt.wantStderr)
		})
	}
}

func TestServeRejectsAddressVariables(t *testing.T) {
	for _, name := range []string{settings.EnvListenAddr, settings.EnvMetricsAddr, settings.EnvHealthAddr} {
		t.Run(name, func(t *testing.T) {
			// Arrange
			t.Setenv(name, "8080")
			dir := t.TempDir()
			var stdout, stderr bytes.Buffer

			// Act
			code := Serve([]string{"-web", dir, filepath.Join("..", "..", "..", "example-instance")}, &stdout, &stderr)

			// Assert
			if code != 2 {
				t.Errorf("exit code %d, want 2", code)
			}
			checkOutput(t, "stderr", stderr.String(), name+`: invalid value "8080"`)
		})
	}
}

func checkOutput(t *testing.T, stream, got, want string) {
	t.Helper()
	if want == "" && got != "" || !strings.Contains(got, want) {
		t.Errorf("%s = %q, want %q in it", stream, got, want)
	}
}

func TestCommandsAbortOnAnOutdatedSchema(t *testing.T) {
	// Arrange
	outdated := t.TempDir()
	// The unknown field stands for one an older format had: the version has
	// to be reported, not the field.
	if err := os.WriteFile(filepath.Join(outdated, "instance.json"), []byte(`{"name": "Kiez", "oldField": true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	web := t.TempDir()

	for _, argv := range [][]string{
		{"fetch", outdated},
		{"build-site", "-web", web, outdated},
		{"serve", "-web", web, outdated},
	} {
		t.Run(argv[0], func(t *testing.T) {
			var stdout, stderr bytes.Buffer

			// Act
			code := Main(argv, &stdout, &stderr)

			// Assert
			if code != 2 {
				t.Errorf("exit code %d, want 2", code)
			}
			checkOutput(t, "stderr", stderr.String(), "migrate the instance with the config UI")
			entries, err := os.ReadDir(outdated)
			if err != nil || len(entries) != 1 {
				t.Errorf("instance holds %d entries, err %v; want only instance.json", len(entries), err)
			}
		})
	}
}
