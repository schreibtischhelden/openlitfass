package settings

import (
	"strings"
	"testing"

	"openlitfass/backend/internal/instance"
)

func TestResolveMapTilesPrecedence(t *testing.T) {
	const own, other, third = "tiles/{z}/{x}/{y}.webp", "https://tiles.example/{z}/{x}/{y}.png", "https://maps.example/{z}/{y}/{x}"
	for _, tt := range []struct {
		name       string
		flag       *string
		env, file  string
		want, from string
	}{
		{"default", nil, "", "", "", "default"},
		{"instance.json", nil, "", own, own, "instance.json mapTiles"},
		{"environment overrides instance.json", nil, other, own, other, EnvMapTiles},
		{"flag overrides environment", ptr(third), other, own, third, "-map-tiles"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			clearSettingsEnv(t)
			t.Setenv(EnvMapTiles, tt.env)

			got := mustResolve(t, instance.Config{MapTiles: tt.file}, Flags{MapTiles: tt.flag})

			if got.MapTiles.Value != tt.want || got.MapTiles.Source != tt.from {
				t.Errorf("MapTiles = %q from %q, want %q from %q", got.MapTiles.Value, got.MapTiles.Source, tt.want, tt.from)
			}
			if got.SiteOptions().MapTiles != tt.want {
				t.Errorf("SiteOptions().MapTiles = %q, want %q", got.SiteOptions().MapTiles, tt.want)
			}
			if wantConflict := tt.env != "" && tt.file != ""; (len(got.Conflicts) == 1) != wantConflict {
				t.Errorf("Conflicts = %v, want one: %t", got.Conflicts, wantConflict)
			}
		})
	}
}

func TestParseMapTiles(t *testing.T) {
	for _, valid := range []string{
		"tiles/{z}/{x}/{y}.webp",
		" https://tiles.example:8443/{z}/{x}/{y}@2x.png?v=1 ",
	} {
		if got, err := parseMapTiles(valid); err != nil || got != strings.TrimSpace(valid) {
			t.Errorf("parseMapTiles(%q) = %q, %v", valid, got, err)
		}
	}
	for _, invalid := range []string{
		"tiles/{z}/{x}.png",
		"tiles/{z}/{x}/{y}/{y}.png",
		"/tiles/{z}/{x}/{y}.png",
		"//tiles.example/{z}/{x}/{y}.png",
		"http://tiles.example/{z}/{x}/{y}.png",
		"https://user:secret@tiles.example/{z}/{x}/{y}.png",
		"javascript:{z}{x}{y}",
		"https://{s}.tiles.example/{z}/{x}/{y}.png",
		`tiles/{z}/{x}/{y}.png" onerror="x`,
	} {
		if got, err := parseMapTiles(invalid); err == nil {
			t.Errorf("parseMapTiles(%q) = %q, want an error", invalid, got)
		}
	}
}
