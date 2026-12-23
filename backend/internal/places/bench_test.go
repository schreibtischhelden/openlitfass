package places

import (
	"encoding/json"
	"fmt"
	"testing"

	"openlitfass/backend/internal/model"
)

// BenchmarkAssign resolves the places of 518 events among 79 places, the
// size of a district instance. Compare branches with scripts/check.sh bench.
func BenchmarkAssign(b *testing.B) {
	list := make([]Place, 79)
	for i := range list {
		list[i] = Place{
			ID:    fmt.Sprintf("ort-%d", i),
			Name:  fmt.Sprintf("Kulturhaus Weißenseer Höfe %d", i),
			Type:  "Ort",
			Match: []string{fmt.Sprintf("Weißenseer Höfe %d,", i), fmt.Sprintf("Grünstraße %d,", i)},
			Refs:  []string{fmt.Sprintf("vow:%d", i)},
		}
	}
	data, err := json.Marshal(File{Types: []Type{{Name: "Ort", Icon: []string{"M0 0"}}}, Places: list})
	if err != nil {
		b.Fatal(err)
	}
	f, err := load(write(b, string(data)))
	if err != nil {
		b.Fatal(err)
	}

	// Most events are found by their text, some by reference, some not at all.
	events := make([]model.Event, 518)
	for i := range events {
		e := &events[i]
		e.Location = model.Location{
			Name:    fmt.Sprintf("Kulturhaus Weißenseer Höfe %d, Großer Saal", i%79),
			Address: fmt.Sprintf("Grünstraße %d, 13086 Berlin-Weißensee", i%79),
		}
		switch {
		case i%5 == 0:
			e.Place = fmt.Sprintf("vow:%d", i%79)
		case i%7 == 0:
			e.Location = model.Location{Name: "Schloßpark Schönhausen", Address: "Tschaikowskistraße 1, 13156 Berlin"}
		}
	}

	b.ReportAllocs()
	for b.Loop() {
		f.Assign(events)
	}
}
