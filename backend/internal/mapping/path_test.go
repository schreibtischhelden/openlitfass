package mapping

import (
	"reflect"
	"strings"
	"testing"
)

func TestValues(t *testing.T) {
	tree := map[string]interface{}{
		"id": "a",
		"items": []interface{}{
			map[string]interface{}{"id": "1", "tags": []interface{}{"x", "y"}},
			map[string]interface{}{"id": "2"},
		},
	}
	tests := []struct {
		name, path string
		want       []interface{}
	}{
		{"single value", "id", []interface{}{"a"}},
		{"every element", "items.*.id", []interface{}{"1", "2"}},
		{"path ending on an array", "items.0.tags", []interface{}{"x", "y"}},
		{"index", "items.1.id", []interface{}{"2"}},
		{"missing key", "items.*.none", nil},
		{"star on a non-array", "id.*", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Values(tree, strings.Split(tt.path, "."))
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Values(%q) = %v, want %v", tt.path, got, tt.want)
			}
		})
	}
}
