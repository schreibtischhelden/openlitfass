package settings

import (
	"bytes"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"openlitfass/backend/internal/instance"
)

func TestResolveLanguagePrecedence(t *testing.T) {
	tests := []struct {
		name       string
		flag       *string
		env        string
		file       string
		want       string
		wantSource string
	}{
		{"default", nil, "", "", "en", "default"},
		{"instance.json", nil, "", "de", "de", "instance.json language"},
		{"environment overrides instance.json", nil, "en", "de", "en", EnvLanguage},
		{"flag overrides environment", ptr("de-AT"), "en", "de", "de-AT", "-language"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			clearSettingsEnv(t)
			t.Setenv(EnvLanguage, tt.env)

			// Act
			got := mustResolve(t, instance.Config{Language: tt.file}, Flags{Language: tt.flag})

			// Assert
			if got.Language.Value != tt.want || got.Language.Source != tt.wantSource {
				t.Errorf("Language = %q from %q, want %q from %q", got.Language.Value, got.Language.Source, tt.want, tt.wantSource)
			}
			if got.SiteOptions().Language != tt.want {
				t.Errorf("SiteOptions().Language = %q, want %q", got.SiteOptions().Language, tt.want)
			}
		})
	}
}

func TestResolveLanguagesPrecedence(t *testing.T) {
	tests := []struct {
		name       string
		flag       *string
		env        string
		file       []string
		want       []string
		wantSource string
	}{
		{"default", nil, "", nil, nil, "default"},
		{"instance.json", nil, "", []string{"DE"}, []string{"de"}, "instance.json languages"},
		{"empty list in instance.json", nil, "", []string{}, nil, "instance.json languages"},
		{"environment overrides instance.json", nil, " de ", []string{}, []string{"de"}, EnvLanguages},
		{"flag overrides environment", ptr(""), "de", nil, nil, "-languages"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			clearSettingsEnv(t)
			t.Setenv(EnvLanguages, tt.env)

			// Act
			got := mustResolve(t, instance.Config{Languages: tt.file}, Flags{Languages: tt.flag})

			// Assert
			if !slices.Equal(got.SiteOptions().Languages, tt.want) || got.Languages.Source != tt.wantSource {
				t.Errorf("Languages = %q from %q, want %q from %q", got.SiteOptions().Languages, got.Languages.Source, tt.want, tt.wantSource)
			}
		})
	}
}

func TestResolveLanguagesRefusesInvalidValues(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		cfg  instance.Config
		want string
	}{
		{"malformed language", nil, instance.Config{Language: "de_DE"}, `instance.json language: invalid value "de_DE"`},
		{"malformed variable", map[string]string{EnvLanguage: "German"}, instance.Config{}, `OL_LANGUAGE: invalid value "German"`},
		{"language without catalogue", nil, instance.Config{Languages: []string{"fr"}}, `unknown interface language "fr", want one of de, en`},
		{"region in the list", nil, instance.Config{Languages: []string{"de-AT"}}, `unknown interface language "de-AT"`},
		{"two languages in one item", nil, instance.Config{Languages: []string{"en,de"}}, `unknown interface language "en,de"`},
		{"empty item in the variable", map[string]string{EnvLanguages: "de,"}, instance.Config{}, `OL_LANGUAGES: invalid value "de,"`},
		{"listed twice", nil, instance.Config{Language: "en", Languages: []string{"de", "De"}}, `"de" is listed twice`},
		{"same as language", nil, instance.Config{Language: "de-AT", Languages: []string{"de"}}, `"de" is already the language (instance.json language)`},
		{"same as the default language", nil, instance.Config{Languages: []string{"en"}}, `"en" is already the language (default)`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			clearSettingsEnv(t)
			for k, v := range tt.env {
				t.Setenv(k, v)
			}

			// Act
			_, err := Resolve(tt.cfg, Flags{})

			// Assert
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want one containing %q", err, tt.want)
			}
		})
	}
}

func TestResolveLanguageReportsConflict(t *testing.T) {
	// Arrange
	clearSettingsEnv(t)
	t.Setenv(EnvLanguage, "en")

	// Act
	got := mustResolve(t, instance.Config{Language: "de"}, Flags{})

	// Assert
	want := Conflict{Env: EnvLanguage, EnvValue: "en", Key: "language", FileValue: "de", Value: "en", Source: EnvLanguage}
	if !slices.Contains(got.Conflicts, want) {
		t.Errorf("Conflicts = %+v, want %+v", got.Conflicts, want)
	}
}

func TestLogUntranslated(t *testing.T) {
	for language, warns := range map[string]bool{"en": false, "de-AT": false, "fr": true} {
		t.Run(language, func(t *testing.T) {
			// Arrange
			clearSettingsEnv(t)
			var out bytes.Buffer
			s := mustResolve(t, instance.Config{Language: language}, Flags{})

			// Act
			s.LogUntranslated(slog.New(slog.NewTextHandler(&out, nil)))

			// Assert
			if got := strings.Contains(out.String(), "no interface texts"); got != warns {
				t.Errorf("warned = %t, want %t: %s", got, warns, out.String())
			}
		})
	}
}
