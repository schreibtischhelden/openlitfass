package config

import (
	"errors"
	"fmt"
	"math"
)

// Area is SourceConfig.Area: a circle of RadiusKm kilometres around the
// point Lat/Lng.
type Area struct {
	Lat      float64 `json:"lat"`
	Lng      float64 `json:"lng"`
	RadiusKm float64 `json:"radiusKm"`
}

// Validate reports an area that can't keep anything sensible.
func (a *Area) Validate() error {
	switch {
	case a.Lat < -90 || a.Lat > 90:
		return fmt.Errorf("area: lat %v must be between -90 and 90", a.Lat)
	case a.Lng < -180 || a.Lng > 180:
		return fmt.Errorf("area: lng %v must be between -180 and 180", a.Lng)
	case !(a.RadiusKm > 0):
		return errors.New("area: radiusKm must be greater than 0")
	}
	return nil
}

// Contains reports whether lat/lng lies within the area.
func (a *Area) Contains(lat, lng float64) bool {
	return DistanceKm(a.Lat, a.Lng, lat, lng) <= a.RadiusKm
}

// DistanceKm is the great-circle distance between two points (haversine,
// mean earth radius).
func DistanceKm(lat1, lng1, lat2, lng2 float64) float64 {
	const earthRadiusKm = 6371.0088
	rad := math.Pi / 180
	dLat := (lat2 - lat1) * rad
	dLng := (lng2 - lng1) * rad
	h := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLng/2)*math.Sin(dLng/2)
	return 2 * earthRadiusKm * math.Asin(math.Sqrt(math.Min(1, h)))
}
