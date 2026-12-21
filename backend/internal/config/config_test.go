package config

import (
	"bytes"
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
