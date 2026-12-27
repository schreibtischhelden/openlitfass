package site

import (
	"os"
	"path/filepath"
	"strings"

	"openlitfass/backend/internal/instance"
)

// osmTiles are the tiles of a site without mapTiles.
const osmTiles = "https://tile.openstreetmap.org/{z}/{x}/{y}.png"

// darkDir is the directory of the tiles for dark mode, next to the zoom
// levels of the light ones. render-map.yml writes it.
const darkDir = "dark"

// mapView is what the maps of a page need to know, as JSON in the element
// #map (web/index.html, web/templates/layout.html; read by js/lib/map-source.js).
type mapView struct {
	// Tiles is the address with {z}, {x} and {y}; a path within the site is
	// relative to the page.
	Tiles string `json:"tiles"`
	// DarkTiles is the same for dark mode, empty without tiles of its own.
	DarkTiles string            `json:"darkTiles,omitempty"`
	Area      *instance.MapArea `json:"area,omitempty"`
	MinZoom   int               `json:"minZoom"`
	MaxZoom   int               `json:"maxZoom"`
	// Border is the outline file of mapBorder, relative to the page.
	Border string `json:"border,omitempty"`
}

// mapViewOf returns the maps of a page. darkTiles comes from darkTilesOf,
// assets is the relative path from the page to the site root.
func mapViewOf(c instance.Config, darkTiles, assets string) mapView {
	v := mapView{Tiles: c.MapTiles, Area: c.MapArea}
	v.MinZoom, v.MaxZoom = c.MapZoom()
	if c.MapBorder != 0 {
		v.Border = assets + borderFile
	}
	if darkTiles != "" {
		v.DarkTiles = assets + darkTiles
	}
	switch {
	case v.Tiles == "":
		v.Tiles = osmTiles
	case !strings.Contains(v.Tiles, "://"):
		v.Tiles = assets + v.Tiles
	}
	return v
}

// darkTilesOf returns the address of the tiles for dark mode below out, such
// as tiles/dark/{z}/{x}/{y}.webp for tiles/{z}/{x}/{y}.webp; empty when the
// site has none, so that no page asks for tiles that are not there.
func darkTilesOf(out, tiles string) string {
	if strings.Contains(tiles, "://") {
		return ""
	}
	fixed, _, found := strings.Cut(tiles, "{")
	if !found {
		return ""
	}
	base := fixed[:strings.LastIndex(fixed, "/")+1]
	dir := filepath.FromSlash(base + darkDir)
	if !filepath.IsLocal(dir) {
		return ""
	}
	if info, err := os.Stat(filepath.Join(out, dir)); err != nil || !info.IsDir() {
		return ""
	}
	return base + darkDir + "/" + tiles[len(base):]
}
