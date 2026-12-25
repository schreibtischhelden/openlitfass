package commands

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"maps"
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
		{"address-index as subcommand", []string{"openlitfass", "address-index", "-h"}, 0, "  address-index [-out", ""},
		{"address-index with an argument", []string{"openlitfass", "address-index", "x"}, 2, "", "takes no arguments"},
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

func TestCommandsStopOnASchemaTheyCannotRun(t *testing.T) {
	// Arrange
	web := t.TempDir()
	for name, tt := range map[string]struct{ body, want string }{
		// The unknown field stands for one an older format had: both the
		// version and the field are reported.
		"outdated with a field Load rejects": {`{"name": "Kiez", "oldField": true}`, "migrate its files with the config UI"},
		"newer":                              {`{"schemaVersion": "99.0.0", "name": "Kiez"}`, "update the openLitfass image"},
		"invalid":                            {`{"schemaVersion": "0.16", "name": "Kiez"}`, "must be a version"},
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "instance.json"), []byte(tt.body), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, argv := range [][]string{
			{"fetch", dir},
			{"build-site", "-web", web, dir},
			{"serve", "-web", web, dir},
		} {
			t.Run(name+"/"+argv[0], func(t *testing.T) {
				var stdout, stderr bytes.Buffer

				// Act
				code := Main(argv, &stdout, &stderr)

				// Assert
				if code != 2 {
					t.Errorf("exit code %d, want 2", code)
				}
				checkOutput(t, "stderr", stderr.String(), tt.want)
				checkOutput(t, "stderr", stderr.String(), "instance not loaded")
				entries, err := os.ReadDir(dir)
				if err != nil || len(entries) != 1 {
					t.Errorf("instance holds %d entries, err %v; want only instance.json", len(entries), err)
				}
			})
		}
	}
}

// migrationCase is the first case of the config UI's migrations (copied to
// the instance package's testdata): a 0.15.0 instance with German theme
// tokens and no language, before and after the migration.
func migrationCase(t *testing.T) (before, after map[string]string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "instance", "testdata", "migrations", "cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct{ Before, After map[string]string }
	if err := json.Unmarshal(raw, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("cases: %v", err)
	}
	return cases[0].Before, cases[0].After
}

func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// readTree returns the files below dir by slash-separated path.
func readTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		files[filepath.ToSlash(rel)] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// An outdated instance runs, migrated in memory: every run logs the outdated
// format as an error, the exit code is 0, build-site builds the same site as
// from the migrated files, and the instance's files stay as they are.
func TestCommandsRunAnOutdatedInstance(t *testing.T) {
	// Arrange
	web := filepath.Join("..", "..", "..", "web")
	before, after := migrationCase(t)
	// fetch needs a category registry; the case has none.
	before["categories.json"] = `{"fallback": "Kultur", "categories": [{"name": "Kultur", "icon": ["M0 0h24v24H0z"]}]}`
	outdated := writeFiles(t, before)
	migrated := writeFiles(t, after)
	outdatedSite, migratedSite := t.TempDir(), t.TempDir()

	for _, tt := range []struct {
		argv     []string
		outdated bool
	}{
		{[]string{"fetch", outdated}, true},
		{[]string{"build-site", "-web", web, "-out", outdatedSite, outdated}, true},
		{[]string{"build-site", "-web", web, "-out", migratedSite, migrated}, false},
	} {
		var stdout, stderr bytes.Buffer

		// Act
		code := Main(tt.argv, &stdout, &stderr)

		// Assert
		if code != 0 {
			t.Fatalf("%q: exit code %d, want 0; stderr %s", tt.argv, code, stderr.String())
		}
		logged := strings.Contains(stderr.String(), "level=ERROR msg="+`"`+outdatedMessage+`"`) &&
			strings.Contains(stderr.String(), "migrate its files with the config UI at https://config.openlitfass.org")
		if logged != tt.outdated {
			t.Errorf("%q: outdated format logged %v, want %v; stderr %s", tt.argv, logged, tt.outdated, stderr.String())
		}
	}
	got, want := readTree(t, outdatedSite), readTree(t, migratedSite)
	if !maps.Equal(got, want) {
		for name := range want {
			if got[name] != want[name] {
				t.Errorf("site file %s differs", name)
			}
		}
		t.Errorf("site has %d files, want %d", len(got), len(want))
	}
	files := readTree(t, outdated)
	for name, text := range before {
		if files[name] != text {
			t.Errorf("instance file %s changed", name)
		}
	}
}
