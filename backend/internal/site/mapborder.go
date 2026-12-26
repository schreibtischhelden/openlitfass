package site

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// borderFile is the outline of the place of mapBorder, next to the tiles.
// render-map.yml writes it, the instance brings it in site/tiles/.
const borderFile = "tiles/border.json"

// maxBorderBytes is far above the outline of a district simplified to 10 m.
const maxBorderBytes = 1 << 20

// outline is borderFile: rings of [longitude, latitude].
type outline struct {
	Relation int            `json:"relation"`
	Rings    [][][2]float64 `json:"rings"`
}

// checkBorder reports why the site in out has no outline of relation; nil
// also when no border is wanted.
func checkBorder(out string, relation int) error {
	if relation == 0 {
		return nil
	}
	file := filepath.Join(out, filepath.FromSlash(borderFile))
	info, err := os.Stat(file)
	if err != nil {
		return fmt.Errorf("outline: %w", err)
	}
	if info.Size() > maxBorderBytes {
		return fmt.Errorf("%s is larger than %d bytes", borderFile, maxBorderBytes)
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return fmt.Errorf("outline: %w", err)
	}
	var o outline
	if err := json.Unmarshal(raw, &o); err != nil {
		return fmt.Errorf("%s: %w", borderFile, err)
	}
	if o.Relation != relation {
		return fmt.Errorf("%s is of the relation %d, not of %d", borderFile, o.Relation, relation)
	}
	if len(o.Rings) == 0 {
		return errors.New(borderFile + " has no outline")
	}
	for _, ring := range o.Rings {
		if len(ring) < 3 {
			return errors.New(borderFile + " has a ring of less than three points")
		}
	}
	return nil
}
