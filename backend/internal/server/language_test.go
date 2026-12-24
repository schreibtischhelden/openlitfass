package server

import (
	"os"
	"path/filepath"
	"testing"

	"openlitfass/backend/internal/i18n"
	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/settings"
)

func TestErrorTextUsesTheResolvedLanguage(t *testing.T) {
	webDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(webDir, i18n.Dir), 0o750); err != nil {
		t.Fatal(err)
	}
	for _, language := range []string{"de", "en"} {
		texts := []byte(`{"backend.server.building": "` + language + `"}`)
		if err := os.WriteFile(filepath.Join(webDir, i18n.Dir, language+".json"), texts, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, tt := range map[string]struct{ option, config, want string }{
		"default":                         {"", "", "en"},
		"instance.json":                   {"", "de", "de"},
		"setting overrides instance.json": {"en", "de", "en"},
	} {
		t.Run(name, func(t *testing.T) {
			// Arrange
			s := &Server{
				Instance: instance.Instance{Config: instance.Config{Language: tt.config}},
				WebDir:   webDir,
				Options:  settings.SiteOptions{Language: tt.option},
			}

			// Act
			got := s.errorText("backend.server.building")

			// Assert
			if got != tt.want {
				t.Errorf("errorText() = %q, want %q", got, tt.want)
			}
		})
	}
}
