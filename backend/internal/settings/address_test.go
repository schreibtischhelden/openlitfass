package settings

import (
	"strings"
	"testing"

	"openlitfass/backend/internal/instance"
)

func TestResolveAddresses(t *testing.T) {
	tests := []struct {
		name     string
		value    string
		optional bool
		valid    bool
	}{
		{"port only", ":8080", false, true},
		{"host and port", "127.0.0.1:8081", false, true},
		{"IPv6", "[::1]:8080", false, true},
		{"any port", "127.0.0.1:0", false, true},
		{"empty and optional", "", true, true},
		{"empty listen address", "", false, false},
		{"colon forgotten", "8080", false, false},
		{"host without port", "localhost", true, false},
		{"IPv6 without brackets", "::1:8080", true, false},
		{"port out of range", ":80800", false, false},
		{"unknown port name", ":nope", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			flags := Flags{Addresses: []Address{{Source: "OL_LISTEN_ADDR", Value: tt.value, Optional: tt.optional}}}

			// Act
			_, err := Resolve(instance.Config{}, flags)

			// Assert
			switch {
			case tt.valid && err != nil:
				t.Errorf("Resolve: %v, want no error", err)
			case !tt.valid && (err == nil || !strings.Contains(err.Error(), "OL_LISTEN_ADDR: invalid value")):
				t.Errorf("Resolve: %v, want an error naming OL_LISTEN_ADDR", err)
			}
		})
	}
}
