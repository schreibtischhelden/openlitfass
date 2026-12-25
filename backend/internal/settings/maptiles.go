package settings

import (
	"errors"
	"net/url"
	"regexp"
	"strings"

	"openlitfass/backend/internal/instance"
)

// EnvMapTiles is the address of the map tiles; instance.json mapTiles.
const EnvMapTiles = "OL_MAP_TILES"

// tilePath is what a tile address may consist of once its placeholders are
// gone: the characters of a URL without those that end an attribute or start
// a query of its own kind.
var tilePath = regexp.MustCompile(`^[A-Za-z0-9._~:/?&=%@+,-]*$`)

// parseMapTiles checks the address of the map tiles: an https URL or a path
// within the site, with {z}, {x} and {y} once each.
func parseMapTiles(s string) (string, error) {
	s = strings.TrimSpace(s)
	rest := s
	for _, p := range []string{"{z}", "{x}", "{y}"} {
		if strings.Count(s, p) != 1 {
			return "", errors.New("want {z}, {x} and {y} once each, such as tiles/{z}/{x}/{y}.webp")
		}
		rest = strings.Replace(rest, p, "0", 1)
	}
	u, err := url.Parse(rest)
	if err != nil || !tilePath.MatchString(rest) {
		return "", errors.New("not a valid address")
	}
	if u.Scheme == "https" && u.Host != "" && u.User == nil {
		return s, nil
	}
	if u.Scheme != "" || u.Host != "" || strings.HasPrefix(s, "/") {
		return "", errors.New("want an https address or a path within the site without a leading slash")
	}
	return s, nil
}

// resolveMapTiles resolves the address of the map tiles into s; empty stands
// for the servers of OpenStreetMap.
func resolveMapTiles(r *resolver, c instance.Config, f Flags, s *Settings) {
	var flag, file *string
	if f.MapTiles != nil {
		flag = checkedText(r, "-map-tiles", *f.MapTiles, parseMapTiles)
	}
	if c.MapTiles != "" {
		file = checkedText(r, "instance.json mapTiles", c.MapTiles, parseMapTiles)
	}
	s.MapTiles = resolve(r, layers[string]{
		flagName: "map-tiles", flag: flag,
		env: EnvMapTiles, parse: parseMapTiles,
		key: "mapTiles", file: file,
		def: Setting[string]{Value: "", Source: "default"},
	})
}
