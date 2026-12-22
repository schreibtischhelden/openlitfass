package config

import (
	"bytes"
	"errors"
	"log"
	"os"
	"path/filepath"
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

func TestLoadDirReportsSkippedSourceFiles(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	files := map[string]string{
		"other.json":     `{"type":"ical","url":"https://example.org/cal.ics"}`,
		"stralsund.json": "",
		"broken.json":    `{"type":`,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// A dangling link can't be read, also by root (the tests run as root
	// in the container, where file permissions don't stop a read).
	if err := os.Symlink(filepath.Join(dir, "gone"), filepath.Join(dir, "unreadable.json")); err != nil {
		t.Fatal(err)
	}
	logs := captureLog(t)

	// Act
	l, err := LoadDir(dir)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Configs) != 1 || l.Configs[0].Name != "other" {
		t.Errorf("configs = %+v, want only the valid source", l.Configs)
	}
	var names []string
	for _, s := range l.Skipped {
		names = append(names, s.Name)
		if s.Path != filepath.Join(dir, s.Name+".json") || s.Err == nil {
			t.Errorf("skipped %+v, want its path and error", s)
		}
	}
	if got, want := strings.Join(names, ","), "broken,stralsund,unreadable"; got != want {
		t.Errorf("skipped = %s, want %s", got, want)
	}
	if !errors.Is(l.Skipped[1].Err, ErrEmptyFile) {
		t.Errorf("empty file error = %v, want ErrEmptyFile", l.Skipped[1].Err)
	}
	if l.Missing {
		t.Error("Missing set for an existing directory")
	}
	if logs.Len() != 0 {
		t.Errorf("log = %q, want nothing: the caller reports skipped files", logs)
	}
}

func TestLoadDirMissingAndUnlistable(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	notADir := filepath.Join(dir, "sources")
	if err := os.WriteFile(notADir, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	// Act
	missing, errMissing := LoadDir(filepath.Join(dir, "nothing"))
	_, errList := LoadDir(notADir)

	// Assert
	if errMissing != nil || !missing.Missing || len(missing.Configs) != 0 {
		t.Errorf("missing dir = %+v, %v; want Missing and no error", missing, errMissing)
	}
	if errList == nil {
		t.Error("a directory that can't be listed gave no error")
	}
}

func TestParseSourceChecksAuthEnv(t *testing.T) {
	// Act
	_, errHTTP := parseSource([]byte(`{"type":"ical","url":"http://example.org/cal.ics","authEnv":"OL_AUTH_X"}`))
	c, errOK := parseSource([]byte(`{"type":"ical","url":"https://example.org/cal.ics","authEnv":"OL_AUTH_X"}`))

	// Assert
	if errHTTP == nil {
		t.Error("a source with authEnv and an http url was accepted")
	}
	if errOK != nil || c.AuthEnv != "OL_AUTH_X" {
		t.Errorf("authEnv, err = %q, %v", c.AuthEnv, errOK)
	}
}
