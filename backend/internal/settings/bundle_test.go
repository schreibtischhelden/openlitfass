package settings

import (
	"testing"

	"openlitfass/backend/internal/instance"
)

func TestBundleIsOnUnlessSwitchedOff(t *testing.T) {
	off := false
	tests := []struct {
		name      string
		env       string
		flag      *bool
		unbundled bool
	}{
		{"default", "", nil, false},
		{"variable", "false", nil, true},
		{"flag", "", &off, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			t.Setenv(EnvBundle, tt.env)

			// Act
			s, err := Resolve(instance.Config{}, Flags{Bundle: tt.flag})

			// Assert
			if err != nil {
				t.Fatal(err)
			}
			if got := s.SiteOptions().Unbundled; got != tt.unbundled {
				t.Errorf("Unbundled = %t, want %t", got, tt.unbundled)
			}
		})
	}
}
