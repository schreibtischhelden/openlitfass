package site

import (
	"strings"

	"openlitfass/backend/internal/instance"
)

// osmTiles are the tiles of a site without mapTiles.
const osmTiles = "https://tile.openstreetmap.org/{z}/{x}/{y}.png"

// mapView is what the maps of a page need to know, as JSON in the element
// #map (web/index.html, web/templates/layout.html; read by js/lib/map-source.js).
type mapView struct {
	// Tiles is the address with {z}, {x} and {y}; a path within the site is
	// relative to the page.
	Tiles   string            `json:"tiles"`
	Area    *instance.MapArea `json:"area,omitempty"`
	MinZoom int               `json:"minZoom"`
	MaxZoom int               `json:"maxZoom"`
	// Border is the outline file of mapBorder, relative to the page.
	Border string `json:"border,omitempty"`
}

// mapViewOf returns the maps of a page. assets is the relative path from the
// page to the site root.
func mapViewOf(c instance.Config, assets string) mapView {
	v := mapView{Tiles: c.MapTiles, Area: c.MapArea}
	v.MinZoom, v.MaxZoom = c.MapZoom()
	if c.MapBorder != 0 {
		v.Border = assets + borderFile
	}
	switch {
	case v.Tiles == "":
		v.Tiles = osmTiles
	case !strings.Contains(v.Tiles, "://"):
		v.Tiles = assets + v.Tiles
	}
	return v
}
