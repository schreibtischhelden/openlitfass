// Package addresses finds the coordinates of a postal address in an index
// made from OpenStreetMap data (Build), without asking a geocoder. The index
// covers the area of the instance's map; an address that does not match
// clearly has no coordinates rather than wrong ones.
package addresses

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"slices"
)

// License is written into every index: it is a database derived from
// OpenStreetMap.
const License = "Contains information from OpenStreetMap (https://www.openstreetmap.org/copyright), made available under the Open Database License (ODbL) 1.0."

// Point is a latitude and a longitude in degrees.
type Point [2]float64

// Street is one street or square. Streets of the same name are one entry;
// their postcodes tell them apart.
type Street struct {
	Name string `json:"name"`
	// Middle is the point for an address without a house number. It is
	// missing where it would mislead: a long street, or several of the name.
	Middle *Point `json:"middle,omitempty"`
	// Numbers maps postcode -> house number -> point. The postcode is ""
	// for map data without one.
	Numbers map[string]map[string]Point `json:"numbers,omitempty"`
}

// Index is the address index of an instance. A nil Index finds nothing.
type Index struct {
	License string   `json:"license"`
	Streets []Street `json:"streets"`

	byKey     map[string][]int // streetKey -> indexes in Streets
	postcodes map[string]bool
}

// Load reads the index at path. A missing file is not an error: it returns
// (nil, nil), and no address is found.
func Load(path string) (*Index, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var x Index
	if err := json.Unmarshal(data, &x); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if err := x.check(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	x.prepare()
	return &x, nil
}

func (x *Index) check() error {
	if len(x.Streets) == 0 {
		return errors.New("no streets")
	}
	for _, s := range x.Streets {
		if s.Middle != nil && !s.Middle.valid() {
			return fmt.Errorf("street %q: invalid point", s.Name)
		}
		for _, numbers := range s.Numbers {
			for number, p := range numbers {
				if !p.valid() {
					return fmt.Errorf("street %q: number %q: invalid point", s.Name, number)
				}
			}
		}
	}
	return nil
}

// prepare builds the lookup tables of Find.
func (x *Index) prepare() {
	x.byKey = make(map[string][]int, len(x.Streets))
	x.postcodes = map[string]bool{}
	for i, s := range x.Streets {
		if key := streetKey(s.Name); key != "" {
			x.byKey[key] = append(x.byKey[key], i)
		}
		for postcode := range s.Numbers {
			if postcode != "" {
				x.postcodes[postcode] = true
			}
		}
	}
}

// Count returns the number of streets and of house numbers.
func (x *Index) Count() (streets, numbers int) {
	for _, s := range x.Streets {
		for _, n := range s.Numbers {
			numbers += len(n)
		}
	}
	return len(x.Streets), numbers
}

func (p Point) valid() bool {
	return math.Abs(p[0]) <= 90 && math.Abs(p[1]) <= 180 && p != Point{}
}

// metresPerDegree of latitude.
const metresPerDegree = 111_195

// metresTo is the distance to q, exact enough within a town.
func (p Point) metresTo(q Point) float64 {
	north := (p[0] - q[0]) * metresPerDegree
	east := (p[1] - q[1]) * metresPerDegree * math.Cos(p[0]*math.Pi/180)
	return math.Hypot(north, east)
}

// samePlace is how far apart, in metres, points may lie that count as one.
const samePlace = 100

// common returns the mean of points if all lie close together. Several shops
// in one house carry the address of the house; two houses of the same
// address in different corners of a town do not make a point.
func common(points []Point) (Point, error) {
	if len(points) == 0 {
		return Point{}, ErrNotFound
	}
	var mean Point
	for _, p := range points {
		mean[0] += p[0] / float64(len(points))
		mean[1] += p[1] / float64(len(points))
	}
	if slices.ContainsFunc(points, func(p Point) bool { return p.metresTo(mean) > samePlace }) {
		return Point{}, ErrSeveral
	}
	return mean, nil
}
