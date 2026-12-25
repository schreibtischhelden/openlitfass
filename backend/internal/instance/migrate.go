package instance

import (
	"regexp"
	"slices"
	"strings"
)

// ThemeFile is the theme of an instance, relative to its site/ directory.
const ThemeFile = "css/theme.css"

// migrationStep brings an instance from the format before version to the
// format of version. The steps mirror those of the config UI
// (site/assets/migrations.js in openlitfass-configui), which migrates the
// files; the core applies them in memory only. Both run the cases in
// testdata/migrations/cases.json, a copy of the config UI's.
type migrationStep struct {
	version string
	// config changes instance.json as loaded.
	config func(*Config)
	// theme renames custom properties in the theme: old name → new name.
	theme map[string]string
}

// tokens016 are the state colours of the theme, which have English names
// since 0.16.0.
var tokens016 = map[string]string{
	"--color-erfolg-100":          "--color-success-100",
	"--color-erfolg-500":          "--color-success-500",
	"--color-erfolg-text-on-500":  "--color-success-text-on-500",
	"--color-warnung-100":         "--color-warning-100",
	"--color-warnung-500":         "--color-warning-500",
	"--color-warnung-text-on-500": "--color-warning-text-on-500",
	"--color-fehler-100":          "--color-danger-100",
	"--color-fehler-500":          "--color-danger-500",
	"--color-fehler-text-on-500":  "--color-danger-text-on-500",
}

// migrationSteps run in order; the last one has the version MinSchemaVersion.
var migrationSteps = []migrationStep{
	{
		version: "0.16.0",
		config: func(c *Config) {
			// Without a language the site was German until now, but the
			// default is "en" from 0.16.0.
			if strings.TrimSpace(c.Language) == "" {
				c.Language = "de"
			}
		},
		theme: tokens016,
	},
}

// Migrate brings an instance whose instance.json has the schemaVersion from
// (as SchemaError.Version reports it for an outdated instance) to
// MinSchemaVersion, in memory: it changes the returned Config and records
// what MigrateTheme renames when the site is built. Files in the instance
// directory stay as they are. An instance that is not older than every step
// is returned as it is.
func (i Instance) Migrate(from string) Instance {
	got, ok := parseVersion(from)
	if !ok {
		return i
	}
	migrated := false
	for _, step := range migrationSteps {
		v, _ := parseVersion(step.version)
		if slices.Compare(v[:], got[:]) <= 0 {
			continue
		}
		step.config(&i.Config)
		if step.theme != nil {
			i.themeRenames = append(slices.Clip(i.themeRenames), step.theme)
		}
		migrated = true
	}
	if migrated {
		i.Config.SchemaVersion = MinSchemaVersion
	}
	return i
}

// MigratesTheme reports whether MigrateTheme changes anything.
func (i Instance) MigratesTheme() bool { return len(i.themeRenames) > 0 }

// MigrateTheme returns the text of the instance's theme (ThemeFile) with the
// custom properties renamed that Migrate found outdated.
func (i Instance) MigrateTheme(css string) string {
	for _, table := range i.themeRenames {
		css = renameTokens(css, table)
	}
	return css
}

// cssWord is a run of name characters, as the config UI matches them, so
// that only whole custom property names are renamed.
var cssWord = regexp.MustCompile(`[\w-]+`)

func renameTokens(css string, table map[string]string) string {
	return cssWord.ReplaceAllStringFunc(css, func(word string) string {
		if renamed, ok := table[word]; ok {
			return renamed
		}
		return word
	})
}
