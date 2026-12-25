package site

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/settings"
)

func TestBuildWithoutBaseURLHasNoSitemap(t *testing.T) {
	webDir, _ := filepath.Abs(filepath.Join("..", "..", "..", "web"))
	root := t.TempDir()
	instDir := filepath.Join(root, "inst")
	writeFile(t, filepath.Join(instDir, "instance.json"), `{"name":"Ohne URL"}`)
	inst, err := instance.Load(instDir)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "out")
	if err := Build(t.Context(), inst, webDir, out, settings.SiteOptions{StaticPages: true, Sitemap: true}, fixedNow, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "sitemap.xml")); err == nil {
		t.Error("sitemap.xml without baseUrl")
	}
	if _, err := os.Stat(filepath.Join(out, enEvents, "index.html")); err != nil {
		t.Error("list page missing")
	}
}

func TestSitemapWithoutStaticPagesListsOnlyStart(t *testing.T) {
	webDir, _ := filepath.Abs(filepath.Join("..", "..", "..", "web"))
	root := t.TempDir()
	instDir := filepath.Join(root, "inst")
	writeFile(t, filepath.Join(instDir, "instance.json"), `{"name":"Nur Sitemap","baseUrl":"https://musterstadt.test"}`)
	inst, err := instance.Load(instDir)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "out")
	if err := Build(t.Context(), inst, webDir, out, settings.SiteOptions{Sitemap: true}, fixedNow, nil); err != nil {
		t.Fatal(err)
	}
	sm := readFile(t, filepath.Join(out, "sitemap.xml"))
	if !strings.Contains(sm, "<loc>https://musterstadt.test/</loc>") || strings.Contains(sm, enEvents) {
		t.Errorf("sitemap:\n%s", sm)
	}
}
