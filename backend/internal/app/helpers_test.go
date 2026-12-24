package app

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/logging"
)

// testInstance writes an empty instance and a minimal web directory.
func testInstance(t *testing.T) (instance.Instance, string) {
	t.Helper()
	root := t.TempDir()
	instDir := filepath.Join(root, "inst")
	web := filepath.Join(root, "web")
	for _, d := range []string{filepath.Join(instDir, "data"), filepath.Join(web, "js"), filepath.Join(web, "locales")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	files := map[string]string{
		filepath.Join(instDir, "instance.json"):       `{"name":"test.events"}`,
		filepath.Join(instDir, "data", "events.json"): `{"events":[]}`,
		filepath.Join(web, "index.html"):              `<html><title>{{.Title}}</title>{{.Logo}}</html>`,
		filepath.Join(web, "locales", "en.json"):      `{"backend.server.building":"Just a moment."}`,
		filepath.Join(web, "logo.svg"):                `<svg></svg>`,
		filepath.Join(web, "sw.js"):                   `const CACHE = "x-__BUILD_ID__";`,
		filepath.Join(web, "js", "app.js"):            `// app`,
	}
	for p, c := range files {
		if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	inst, err := instance.Load(instDir)
	if err != nil {
		t.Fatal(err)
	}
	return inst, web
}

// captureLog returns a logger that writes into the returned buffer, in the
// text format.
func captureLog() (*slog.Logger, *bytes.Buffer) {
	var buf bytes.Buffer
	return logging.New(&buf, logging.FormatText, logging.LevelDebug), &buf
}

func ptr[T any](v T) *T { return &v }
