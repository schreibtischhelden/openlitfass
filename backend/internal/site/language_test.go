package site

import (
	"path/filepath"
	"strings"
	"testing"

	"openlitfass/backend/internal/settings"
)

func TestBuildUsesTheResolvedLanguage(t *testing.T) {
	for name, tt := range map[string]struct {
		opts settings.SiteOptions
		page string
		data string
	}{
		"default": {
			settings.SiteOptions{},
			`<html lang="en">`,
			`"language": "en"`,
		},
		"resolved": {
			settings.SiteOptions{Language: "de-AT", Languages: []string{"en"}},
			`<html lang="de-AT">`,
			`"languages": [`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			// Arrange
			inst, webDir, out := embedInstance(t)
			inst.Config.Language = "" // as in an instance.json without it

			// Act
			err := Build(inst, webDir, out, tt.opts, fixedNow, nil)

			// Assert
			if err != nil {
				t.Fatal(err)
			}
			if got := readFile(t, filepath.Join(out, "index.html")); !strings.Contains(got, tt.page) {
				t.Errorf("index.html does not contain %s", tt.page)
			}
			if got := readFile(t, filepath.Join(out, "data", "site.json")); !strings.Contains(got, tt.data) {
				t.Errorf("data/site.json does not contain %s: %s", tt.data, got)
			}
		})
	}
}
