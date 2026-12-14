package config

import (
	"math"
	"strings"
	"testing"
)

func TestDistanceKm(t *testing.T) {
	// Arrange: Berlin Alexanderplatz to Potsdamer Platz is about 2.6 km,
	// one degree of latitude about 111 km.
	cases := map[string]struct {
		lat1, lng1, lat2, lng2, want float64
	}{
		"same point":     {52.52, 13.41, 52.52, 13.41, 0},
		"alex-potsdamer": {52.5219, 13.4132, 52.5096, 13.3761, 2.85},
		"one degree":     {52, 13, 53, 13, 111.2},
	}
	for name, c := range cases {
		// Act
		got := DistanceKm(c.lat1, c.lng1, c.lat2, c.lng2)

		// Assert
		if math.Abs(got-c.want) > 0.1 {
			t.Errorf("%s: %.3f km, want about %.1f", name, got, c.want)
		}
	}
}

func TestAreaContains(t *testing.T) {
	a := &Area{Lat: 52.55, Lng: 13.47, RadiusKm: 2}
	if !a.Contains(52.555, 13.46) {
		t.Error("point 0.9 km away should be inside")
	}
	if a.Contains(52.52, 13.41) {
		t.Error("point 5 km away should be outside")
	}
}

func TestParseSourceValidatesArea(t *testing.T) {
	cases := map[string]string{
		"lat":      `{"area":{"lat":91,"lng":13,"radiusKm":2}}`,
		"lng":      `{"area":{"lat":52,"lng":-181,"radiusKm":2}}`,
		"radiusKm": `{"area":{"lat":52,"lng":13}}`,
	}
	for want, body := range cases {
		_, err := ParseSource([]byte(body), nil)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want one naming %q", body, err, want)
		}
	}
	c, err := ParseSource([]byte(`{"area":{"lat":52.55,"lng":13.47,"radiusKm":2}}`), nil)
	if err != nil || c.Area == nil || c.Area.RadiusKm != 2 {
		t.Errorf("valid area: %+v, %v", c.Area, err)
	}
}
