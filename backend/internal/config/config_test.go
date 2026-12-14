package config

import (
	"bytes"
	"errors"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return &buf
}

func TestLoadReportsEmptySourceFile(t *testing.T) {
	dir := t.TempDir()
	empty := filepath.Join(dir, "stralsund.json")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "other.json"), []byte(`{"type":"ical","url":"https://example.org/cal.ics"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	logs := captureLog(t)

	configs, err := Load(dir)

	if err != nil {
		t.Fatal(err)
	}
	if len(configs) != 1 || configs[0].Name != "other" {
		t.Errorf("configs = %+v, want only the valid source", configs)
	}
	if got := logs.String(); !strings.Contains(got, "error: source file "+empty+" is empty") {
		t.Errorf("log = %q, want an error naming %s as empty", got, empty)
	}
}

func TestRecordAttemptKeepsContentAndPerm(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "src.json")
	if err := os.WriteFile(path, []byte(`{"type":"ical","url":"https://example.org/cal.ics","label":"Kino > Bühne"}`), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}

	if err := RecordAttempt(path, errors.New("timeout")); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	c, err := parseSource(data)
	if err != nil {
		t.Fatalf("rewritten file does not parse: %v\n%s", err, data)
	}
	if c.URL != "https://example.org/cal.ics" || c.Label != "Kino > Bühne" {
		t.Errorf("content lost: %+v", c)
	}
	if c.Status == nil || c.Status.LastError != "timeout" {
		t.Errorf("status = %+v, want lastError timeout", c.Status)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o640 {
			t.Errorf("perm = %v, want 0640", info.Mode().Perm())
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("directory has %d entries, want only src.json", len(entries))
	}
}
