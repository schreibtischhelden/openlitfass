package places

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openlitfass/backend/internal/model"
)

func TestInherit(t *testing.T) {
	f := &File{Places: []Place{{ID: "farm", Features: []string{FeatureFree, FeatureFamily}}, {ID: "hall"}}}
	amount := 3.0
	events := []model.Event{
		{PlaceID: "farm"},
		{PlaceID: "farm", Price: model.Price{Amount: &amount}},
		{PlaceID: "hall"},
		{},
	}
	f.Inherit(events)
	f.Inherit(events) // again changes nothing

	if e := events[0]; !e.Price.Free || !e.FamilyFriendly || e.TicketRequired {
		t.Errorf("event without details at the farm: %+v", e)
	}
	if e := events[1]; e.Price.Free || e.Price.Amount == nil || !e.FamilyFriendly {
		t.Errorf("an event with a price must keep it: %+v", e)
	}
	for _, e := range events[2:] {
		if e.Price.Free || e.FamilyFriendly {
			t.Errorf("event elsewhere: %+v", e)
		}
	}
}

func TestLoadRejectsUnknownFeature(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	data := `{"types":[{"name":"Ort","icon":["M0 0"]}],"places":[{"id":"a","name":"A","type":"Ort","features":["gratis"]}]}`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Load(path, model.Clock{})
	if err == nil || !strings.Contains(err.Error(), `unknown "gratis"`) {
		t.Fatalf("Load: %v", err)
	}
}
