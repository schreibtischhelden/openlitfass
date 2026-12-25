package places

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"openlitfass/backend/internal/atomicfile"
)

// CoordinatesFile is the file in the data directory of an instance that
// holds the coordinates fetch found for the addresses of places.
const CoordinatesFile = "place-coordinates.json"

// Coordinates are those of one place. They count only as long as the place
// has the address they were found for.
type Coordinates struct {
	Address string  `json:"address"`
	Lat     float64 `json:"lat"`
	Lon     float64 `json:"lon"`
}

// located reports whether p has coordinates.
func (p *Place) located() bool { return p.Lat != 0 || p.Lon != 0 }

// Locate gives every place without coordinates those find returns for its
// address, and returns them by place id.
func (f *File) Locate(find func(address string) (lat, lon float64, ok bool)) map[string]Coordinates {
	found := map[string]Coordinates{}
	for i := range f.Places {
		p := &f.Places[i]
		if p.Address == "" || p.located() {
			continue
		}
		if lat, lon, ok := find(p.Address); ok {
			p.Lat, p.Lon = lat, lon
			found[p.ID] = Coordinates{Address: p.Address, Lat: lat, Lon: lon}
		}
	}
	return found
}

// Apply gives the places without coordinates those of found.
func (f *File) Apply(found map[string]Coordinates) {
	for i := range f.Places {
		p := &f.Places[i]
		if c, ok := found[p.ID]; ok && !p.located() && c.Address == p.Address {
			p.Lat, p.Lon = c.Lat, c.Lon
		}
	}
}

// LoadCoordinates reads the file WriteCoordinates wrote; none is no error.
func LoadCoordinates(path string) (map[string]Coordinates, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var found map[string]Coordinates
	if err := json.Unmarshal(data, &found); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return found, nil
}

// WriteCoordinates writes found to path, and no file if there is nothing.
func WriteCoordinates(path string, found map[string]Coordinates) error {
	if len(found) == 0 {
		if err := os.Remove(path); !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	data, err := json.MarshalIndent(found, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return atomicfile.WriteFile(path, append(data, '\n'), 0o644)
}
