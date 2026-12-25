package site

import (
	"path/filepath"
	"strings"
	"testing"

	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/settings"
)

// buildWithVersion builds a site with static pages from the real web/
// directory, running as version 0.10.0.
func buildWithVersion(t *testing.T, instanceJSON string) string {
	t.Helper()
	webDir, err := filepath.Abs(filepath.Join("..", "..", "..", "web"))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	instDir := filepath.Join(root, "inst")
	writeFile(t, filepath.Join(instDir, "instance.json"), instanceJSON)
	writeFile(t, filepath.Join(instDir, "data", "events.json"), `{"events":[]}`)
	inst, err := instance.Load(instDir)
	if err != nil {
		t.Fatal(err)
	}
	old := settings.Version
	settings.Version = "v0.10.0"
	t.Cleanup(func() { settings.Version = old })
	out := filepath.Join(root, "out")
	if err := Build(t.Context(), inst, webDir, out, settings.SiteOptions{StaticPages: true}, fixedNow, nil); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestShowVersionPutsVersionIntoFooterAndSiteJSON(t *testing.T) {
	// Arrange
	instanceJSON := `{"name":"Testkiez","showVersion":true}`

	// Act
	out := buildWithVersion(t, instanceJSON)

	// Assert
	site := readFile(t, filepath.Join(out, "data", "site.json"))
	if !strings.Contains(site, `"version": "0.10.0"`) {
		t.Errorf("site.json lacks the version:\n%s", site)
	}
	list := readFile(t, filepath.Join(out, enEvents, "index.html"))
	if !strings.Contains(list, `<span class="site-footer__version">openLitfass 0.10.0</span>`) {
		t.Error("static page footer lacks the version")
	}
}

func TestVersionIsNotPublishedByDefault(t *testing.T) {
	// Arrange
	instanceJSON := `{"name":"Testkiez"}`

	// Act
	out := buildWithVersion(t, instanceJSON)

	// Assert
	for _, f := range []string{
		filepath.Join(out, "data", "site.json"),
		filepath.Join(out, enEvents, "index.html"),
		filepath.Join(out, "index.html"),
	} {
		if body := readFile(t, f); strings.Contains(body, "0.10.0") {
			t.Errorf("%s shows the version without showVersion", filepath.Base(f))
		}
	}
}
