package config

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestRecordAttemptKeepsContentAndPerm(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "src.json")
	if err := os.WriteFile(path, []byte(`{"type":"ical","url":"https://musterstadt.test/cal.ics","label":"Kino > Bühne"}`), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}

	if _, err := RecordAttempt(path, errors.New("timeout"), nil); err != nil {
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
	if c.URL != "https://musterstadt.test/cal.ics" || c.Label != "Kino > Bühne" {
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
