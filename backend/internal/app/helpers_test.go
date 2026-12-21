package app

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"testing"

	"openlitfass/backend/internal/instance"
)

// testInstance writes an empty instance and a minimal web directory.
func testInstance(t *testing.T) (instance.Instance, string) {
	t.Helper()
	root := t.TempDir()
	instDir := filepath.Join(root, "inst")
	web := filepath.Join(root, "web")
	for _, d := range []string{filepath.Join(instDir, "data"), filepath.Join(web, "js")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	files := map[string]string{
		filepath.Join(instDir, "instance.json"):       `{"name":"test.events"}`,
		filepath.Join(instDir, "data", "events.json"): `{"events":[]}`,
		filepath.Join(web, "index.html"):              `<html><title>{{.Title}}</title>{{.Logo}}</html>`,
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

// captureLog collects the log output of the test.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev) })
	return &buf
}

func ptr[T any](v T) *T { return &v }
