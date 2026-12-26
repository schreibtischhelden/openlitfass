package addresses

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"openlitfass/backend/internal/places"
)

// maxExtent is the longest a street may be, in metres, for its middle to
// stand for an address without a house number.
const maxExtent = 1000

// sameStreet is how far apart, in metres, the pieces of one street may lie.
const sameStreet = 200

// feature is one line of what "osmium export -f geojsonseq" writes.
type feature struct {
	Properties map[string]any `json:"properties"`
	Geometry   struct {
		Coordinates json.RawMessage `json:"coordinates"`
	} `json:"geometry"`
}

// tag returns the OpenStreetMap tag key of f, "" without it.
func (f feature) tag(key string) string {
	s, _ := f.Properties[key].(string)
	return strings.TrimSpace(s)
}

// isStreet reports whether f, with n points, is a street or a square. Bus stops
// and platforms often have the name of a street they do not lie in.
func (f feature) isStreet(n int) bool {
	highway := f.tag("highway")
	return n > 1 && highway != "" && highway != "platform" || f.tag("place") == "square"
}

// streetData collects what the map data says about one street name.
type streetData struct {
	pieces  [][]Point // the ways and squares of the name
	numbers map[string]map[string][]Point
}

// Build makes an index from r, a sequence of GeoJSON features with their
// OpenStreetMap tags: everything with a house number, the streets and the
// squares. render-map.yml of the example instance shows how to get it.
func Build(r io.Reader) (*Index, error) {
	streets := map[string]*streetData{}
	street := func(name string) *streetData {
		if streets[name] == nil {
			streets[name] = &streetData{numbers: map[string]map[string][]Point{}}
		}
		return streets[name]
	}
	dec := json.NewDecoder(r)
	for n := 1; ; n++ {
		var f feature
		if err := dec.Decode(&f); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, fmt.Errorf("feature %d: %w", n, err)
		}
		points, err := pointsOf(f.Geometry.Coordinates)
		if err != nil {
			return nil, fmt.Errorf("feature %d: %w", n, err)
		}
		if len(points) == 0 {
			continue
		}
		if number := f.tag("addr:housenumber"); number != "" {
			if name := cmp.Or(f.tag("addr:street"), f.tag("addr:place")); name != "" {
				street(name).add(f.tag("addr:postcode"), number, centre(points))
			}
		}
		if name := f.tag("name"); name != "" && f.isStreet(len(points)) {
			s := street(name)
			s.pieces = append(s.pieces, points)
		}
	}
	return indexOf(streets)
}

func indexOf(streets map[string]*streetData) (*Index, error) {
	x := &Index{License: License}
	for name, data := range streets {
		s := Street{Name: name, Middle: middle(data.pieces), Numbers: data.houses()}
		if streetKey(name) != "" && (s.Middle != nil || s.Numbers != nil) {
			x.Streets = append(x.Streets, s)
		}
	}
	if _, numbers := x.Count(); numbers == 0 {
		return nil, errors.New("no house numbers in the map data")
	}
	slices.SortFunc(x.Streets, func(a, b Street) int { return strings.Compare(a.Name, b.Name) })
	x.prepare()
	return x, nil
}

// houses returns the points of the house numbers, without those that are in
// several places; nil if there are none.
func (s *streetData) houses() map[string]map[string]Point {
	houses := map[string]map[string]Point{}
	for postcode, numbers := range s.numbers {
		for number, points := range numbers {
			p, err := common(points)
			if err != nil {
				continue
			}
			if houses[postcode] == nil {
				houses[postcode] = map[string]Point{}
			}
			houses[postcode][number] = p.rounded()
		}
	}
	if len(houses) == 0 {
		return nil
	}
	return houses
}

// add notes that the house or houses of number are at p.
func (s *streetData) add(postcode, number string, p Point) {
	if s.numbers[postcode] == nil {
		s.numbers[postcode] = map[string][]Point{}
	}
	for _, n := range splitNumbers(number) {
		s.numbers[postcode][n] = append(s.numbers[postcode][n], p)
	}
}

var singleNumber = regexp.MustCompile(`^(\d+)\s?([a-z]?)(?:\s*/\s*(\d+)\s?([a-z]?))?(?:$|[^a-z0-9])`)

// splitNumbers returns the house numbers in the value of addr:housenumber as
// Find looks for them: "4;5", "4, 5", "4/5" and "4-6" name two houses each,
// but "4/2" is a flat in one. The numbers between the ends of a range are not
// guessed.
func splitNumbers(value string) []string {
	var numbers []string
	for _, part := range strings.FieldsFunc(places.Fold(value), func(r rune) bool { return strings.ContainsRune(";,-–", r) }) {
		if m := singleNumber.FindStringSubmatch(strings.TrimSpace(part)); m != nil {
			numbers = append(numbers, m[1]+m[2])
			if first, _ := strconv.Atoi(m[1]); m[3] != "" {
				if second, _ := strconv.Atoi(m[3]); second > first {
					numbers = append(numbers, m[3]+m[4])
				}
			}
		}
	}
	return numbers
}

// middle returns the point of a street in the middle of its pieces, nil if
// they are not one street or it is too long for one point.
func middle(pieces [][]Point) *Point {
	if len(pieces) == 0 || !connected(pieces) {
		return nil
	}
	all := slices.Concat(pieces...)
	low, high := bounds(all)
	if low.metresTo(high) > maxExtent {
		return nil
	}
	// A bend can leave the centre far from the street.
	c := centre(all)
	nearest := slices.MinFunc(all, func(a, b Point) int { return cmp.Compare(a.metresTo(c), b.metresTo(c)) })
	p := nearest.rounded()
	return &p
}

// connected reports whether every piece can be reached from the first one
// in steps of at most sameStreet.
func connected(pieces [][]Point) bool {
	reached := make([]bool, len(pieces))
	reached[0] = true
	queue := []int{0}
	for len(queue) > 0 {
		from := pieces[queue[0]]
		queue = queue[1:]
		for i, to := range pieces {
			if !reached[i] && near(from, to) {
				reached[i] = true
				queue = append(queue, i)
			}
		}
	}
	return !slices.Contains(reached, false)
}

func near(a, b []Point) bool {
	return slices.ContainsFunc(a, func(p Point) bool {
		return slices.ContainsFunc(b, func(q Point) bool { return p.metresTo(q) <= sameStreet })
	})
}

func bounds(points []Point) (low, high Point) {
	low, high = points[0], points[0]
	for _, p := range points[1:] {
		for i := range p {
			low[i], high[i] = min(low[i], p[i]), max(high[i], p[i])
		}
	}
	return low, high
}

// centre is the centre of the box around points.
func centre(points []Point) Point {
	low, high := bounds(points)
	return Point{(low[0] + high[0]) / 2, (low[1] + high[1]) / 2}
}

// rounded leaves five decimals, about a metre.
func (p Point) rounded() Point {
	const precision = 1e5
	return Point{math.Round(p[0]*precision) / precision, math.Round(p[1]*precision) / precision}
}

// pointsOf returns the points of the coordinates of any GeoJSON geometry,
// however deep they are nested. GeoJSON has the longitude first.
func pointsOf(coordinates json.RawMessage) ([]Point, error) {
	if len(coordinates) == 0 {
		return nil, nil
	}
	var nested any
	if err := json.Unmarshal(coordinates, &nested); err != nil {
		return nil, err
	}
	var points []Point
	var walk func(v any) error
	walk = func(v any) error {
		list, ok := v.([]any)
		if !ok || len(list) == 0 {
			return errors.New("invalid coordinates")
		}
		if lon, ok := list[0].(float64); ok {
			if len(list) < 2 {
				return errors.New("invalid coordinates")
			}
			lat, ok := list[1].(float64)
			if p := (Point{lat, lon}); ok && p.valid() {
				points = append(points, p)
				return nil
			}
			return errors.New("invalid coordinates")
		}
		for _, inner := range list {
			if err := walk(inner); err != nil {
				return err
			}
		}
		return nil
	}
	return points, walk(nested)
}
