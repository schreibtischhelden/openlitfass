package places

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLocateAndApply(t *testing.T) {
	t.Parallel()
	// Arrange
	newFile := func() *File {
		return &File{Places: []Place{
			{ID: "known", Address: "Musterstraße 4", Lat: 1, Lon: 2},
			{ID: "found", Address: "Musterstraße 6"},
			{ID: "moved", Address: "Musterstraße 8"},
			{ID: "nowhere", Address: "Unbekannt"},
			{ID: "none"},
		}}
	}
	path := filepath.Join(t.TempDir(), "data", CoordinatesFile)

	// Act
	found := newFile().Locate(func(address string) (float64, float64, bool) { return 52.5, 13.4, address != "Unbekannt" })
	if err := WriteCoordinates(path, found); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadCoordinates(path)
	if err != nil {
		t.Fatal(err)
	}
	f := newFile()
	f.Places[2].Address = "Beispielplatz 1" // changed since the run
	f.Apply(loaded)

	// Assert
	want := map[string][2]float64{"known": {1, 2}, "found": {52.5, 13.4}, "moved": {}, "nowhere": {}, "none": {}}
	for _, p := range f.Places {
		if got := [2]float64{p.Lat, p.Lon}; got != want[p.ID] {
			t.Errorf("%s: %v, want %v", p.ID, got, want[p.ID])
		}
	}
	if len(found) != 2 {
		t.Errorf("found %v, want found and moved", found)
	}
}

func TestCoordinatesFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), CoordinatesFile)
	if found, err := LoadCoordinates(path); found != nil || err != nil {
		t.Errorf("missing file: %v, %v", found, err)
	}
	if err := WriteCoordinates(path, nil); err != nil {
		t.Errorf("nothing to write or remove: %v", err)
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadCoordinates(path); err == nil {
		t.Error("broken file: no error")
	}
	if err := WriteCoordinates(path, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("the file of the last run must go when nothing is found any more")
	}
}
