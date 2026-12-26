package site

import (
	"path/filepath"
	"strings"
	"testing"

	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/settings"
)

func TestBuildWritesPagesForRepeatingInboxEvents(t *testing.T) {
	// Arrange
	webDir, err := filepath.Abs(filepath.Join("..", "..", "..", "web"))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	instDir := filepath.Join(root, "inst")
	tomorrow := testNow.AddDate(0, 0, 1).Format("2006-01-02")
	id := "markt@" + tomorrow
	writeFile(t, filepath.Join(instDir, "instance.json"), `{"name":"Testkiez","baseUrl":"https://musterstadt.test"}`)
	writeFile(t, filepath.Join(instDir, "data", "events.json"), `{"events":[
	  {"id":"`+id+`","title":"Markt","date":"`+tomorrow+`","location":{"name":"Platz"},
	   "price":{"free":true,"amount":null},"aliases":["markt-1a2b3c4d"]}
	]}`)
	inst, err := instance.Load(instDir)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "out")

	// Act
	if err := Build(t.Context(), inst, webDir, out, settings.SiteOptions{StaticPages: true, Sitemap: true}, fixedNow, nil); err != nil {
		t.Fatal(err)
	}

	// Assert
	readFile(t, filepath.Join(out, eventsDir, id+".html"))
	if alias := readFile(t, filepath.Join(out, eventsDir, "markt-1a2b3c4d.html")); !strings.Contains(alias, id+".html") {
		t.Errorf("alias page does not lead to %s.html:\n%s", id, alias)
	}
	if sm := readFile(t, filepath.Join(out, "sitemap.xml")); !strings.Contains(sm, id+".html") {
		t.Errorf("sitemap lacks %s.html:\n%s", id, sm)
	}
}
