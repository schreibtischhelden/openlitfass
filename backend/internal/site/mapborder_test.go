package site

import (
	"os"
	"path/filepath"
	"testing"

	"openlitfass/backend/internal/instance"
)

func TestCheckBorder(t *testing.T) {
	t.Parallel()
	const good = `{"relation":408308,"rings":[[[13.4,52.5],[13.5,52.5],[13.5,52.6],[13.4,52.5]]]}`
	for name, tc := range map[string]struct {
		file     string
		relation int
		ok       bool
	}{
		"not wanted":     {"", 0, true},
		"there":          {good, 408308, true},
		"missing":        {"", 408308, false},
		"broken":         {`{"relation":`, 408308, false},
		"another place":  {good, 62422, false},
		"no rings":       {`{"relation":408308,"rings":[]}`, 408308, false},
		"too few points": {`{"relation":408308,"rings":[[[13.4,52.5]]]}`, 408308, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out := t.TempDir()
			if tc.file != "" {
				file := filepath.Join(out, filepath.FromSlash(borderFile))
				if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(file, []byte(tc.file), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if err := checkBorder(out, tc.relation); (err == nil) != tc.ok {
				t.Errorf("checkBorder = %v", err)
			}
		})
	}
}

func TestMapViewNamesTheBorder(t *testing.T) {
	t.Parallel()
	c := instance.Config{MapBorder: 408308}
	if got := mapViewOf(c, "", "../").Border; got != "../tiles/border.json" {
		t.Errorf("Border = %q", got)
	}
	if got := mapViewOf(instance.Config{}, "", "../").Border; got != "" {
		t.Errorf("Border without mapBorder = %q", got)
	}
}
