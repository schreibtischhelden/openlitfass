package instance

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/strictjson"
)

func writeInstance(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "instance.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestLoadTimezone(t *testing.T) {
	for name, tt := range map[string]struct{ body, want string }{
		"unset":  {`{"name":"Kiez"}`, model.DefaultTimezone},
		"set":    {`{"name":"Kiez","timezone":"America/New_York"}`, "America/New_York"},
		"vienna": {`{"name":"Kiez","timezone":"Europe/Vienna"}`, "Europe/Vienna"},
	} {
		t.Run(name, func(t *testing.T) {
			// Arrange
			dir := writeInstance(t, tt.body)

			// Act
			inst, err := Load(dir)

			// Assert
			if err != nil {
				t.Fatal(err)
			}
			if inst.Location == nil || inst.Location.String() != tt.want {
				t.Errorf("Location = %v, want %s", inst.Location, tt.want)
			}
		})
	}
}

func TestLoadRefusesUnknownTimezone(t *testing.T) {
	// Arrange
	dir := writeInstance(t, `{"name":"Kiez","timezone":"Europe/Musterstadt"}`)

	// Act
	_, err := Load(dir)

	// Assert
	if err == nil || !strings.Contains(err.Error(), `"timezone"`) || !strings.Contains(err.Error(), "Europe/Musterstadt") {
		t.Fatalf("err = %v, want one naming the setting and the zone", err)
	}
}

func TestLoadRefusesUnknownField(t *testing.T) {
	// Arrange
	dir := writeInstance(t, `{"name":"Kiez","fuzzy_merge":true}`)

	// Act
	_, err := Load(dir)

	// Assert
	var unknown *strictjson.Error
	if !errors.As(err, &unknown) || !strings.Contains(err.Error(), `instance.json: unknown field "fuzzy_merge"`) {
		t.Errorf("err = %v, want an unknown field error naming the file and the field", err)
	}
}
