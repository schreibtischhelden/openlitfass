package instance

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// migrationCase is one case of the config UI's migrations: the files of an
// instance before and after its migration, by path.
type migrationCase struct {
	Name   string            `json:"name"`
	Before map[string]string `json:"before"`
	After  map[string]string `json:"after"`
}

// migrationCasesFile names the copy of the config UI's cases
// (tests/migrations/cases.json in openlitfass-configui). CONFIGUI_MIGRATIONS
// names the config UI's own file instead, as its parity check sets it.
func migrationCasesFile() string {
	if path := os.Getenv("CONFIGUI_MIGRATIONS"); path != "" {
		return path
	}
	return filepath.Join("testdata", "migrations", "cases.json")
}

func readMigrationCases(t *testing.T) []migrationCase {
	t.Helper()
	raw, err := os.ReadFile(migrationCasesFile())
	if err != nil {
		t.Fatal(err)
	}
	var cases []migrationCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("no cases")
	}
	return cases
}

func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// The core migrates in memory to what the config UI writes: the instance as
// loaded and the theme as built equal those of the migrated files.
func TestMigrationMatchesTheConfigUI(t *testing.T) {
	for _, c := range readMigrationCases(t) {
		t.Run(c.Name, func(t *testing.T) {
			// Arrange
			before := writeFiles(t, c.Before)
			after, err := Load(writeFiles(t, c.After))
			if err != nil {
				t.Fatalf("after the migration: %v", err)
			}

			// Act
			var outdated *SchemaError
			if err := CheckSchema(before, "dev"); !errors.As(err, &outdated) || !outdated.Outdated() {
				t.Fatalf("before the migration: got %v, want an outdated SchemaError", err)
			}
			loaded, err := Load(before)
			if err != nil {
				t.Fatalf("before the migration: %v", err)
			}
			migrated := loaded.Migrate(outdated.Version)

			// Assert
			if !reflect.DeepEqual(migrated.Config, after.Config) {
				t.Errorf("config = %+v\nwant     %+v", migrated.Config, after.Config)
			}
			theme, ok := c.Before["site/"+ThemeFile]
			if !ok {
				return
			}
			if got, want := migrated.MigrateTheme(theme), c.After["site/"+ThemeFile]; got != want {
				t.Errorf("theme = %q\nwant    %q", got, want)
			}
		})
	}
}

func TestMigrate(t *testing.T) {
	german := "a{color:var(--color-erfolg-500)}"
	for name, tt := range map[string]struct {
		language, from    string
		wantLanguage      string
		wantSchema        string
		wantTheme         string
		wantMigratesTheme bool
	}{
		"no language":    {"", "0.15.0", "de", MinSchemaVersion, "a{color:var(--color-success-500)}", true},
		"blank language": {" ", "0.15.0", "de", MinSchemaVersion, "a{color:var(--color-success-500)}", true},
		"language kept":  {"en", "0.9.0", "en", MinSchemaVersion, "a{color:var(--color-success-500)}", true},
		"current":        {"", MinSchemaVersion, "", "", german, false},
		"not a version":  {"", "0.16", "", "", german, false},
	} {
		t.Run(name, func(t *testing.T) {
			// Arrange
			inst := Instance{Config: Config{Language: tt.language}}

			// Act
			got := inst.Migrate(tt.from)

			// Assert
			if got.Config.Language != tt.wantLanguage || got.Config.SchemaVersion != tt.wantSchema {
				t.Errorf("language, schemaVersion = %q, %q; want %q, %q", got.Config.Language, got.Config.SchemaVersion, tt.wantLanguage, tt.wantSchema)
			}
			if got.MigratesTheme() != tt.wantMigratesTheme {
				t.Errorf("MigratesTheme = %v, want %v", got.MigratesTheme(), tt.wantMigratesTheme)
			}
			if theme := got.MigrateTheme(german); theme != tt.wantTheme {
				t.Errorf("theme = %q, want %q", theme, tt.wantTheme)
			}
			if inst.Config.Language != tt.language || inst.MigratesTheme() {
				t.Error("Migrate changed the instance it was called on")
			}
		})
	}
}

// The last step brings an instance to the format the core works with, so
// raising MinSchemaVersion needs a step.
func TestLastMigrationStepIsMinSchemaVersion(t *testing.T) {
	if got := migrationSteps[len(migrationSteps)-1].version; got != MinSchemaVersion {
		t.Errorf("last step %s, want MinSchemaVersion %s", got, MinSchemaVersion)
	}
}

func TestRenameTokensRenamesWholeNamesOnly(t *testing.T) {
	// Arrange
	css := "--color-fehler-500:red;--x-color-fehler-500:red;--color-fehler-5000:red;/* --color-fehler-* */"

	// Act
	got := renameTokens(css, tokens016)

	// Assert
	if want := "--color-danger-500:red;--x-color-fehler-500:red;--color-fehler-5000:red;/* --color-fehler-* */"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
