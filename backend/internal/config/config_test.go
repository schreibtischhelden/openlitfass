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

func TestValidateAuthEnv(t *testing.T) {
	tests := []struct {
		name, env, url, wantErr string
	}{
		{"none", "", "http://example.org/feed", ""},
		{"valid", "OL_AUTH_VERANSTALTER_2", "https://example.org/feed", ""},
		{"other variable", "GITHUB_TOKEN", "https://example.org/feed", "must start with OL_AUTH_"},
		{"prefix only", "OL_AUTH_", "https://example.org/feed", "must start with OL_AUTH_"},
		{"lower case", "OL_AUTH_veranstalter", "https://example.org/feed", "must start with OL_AUTH_"},
		{"http url", "OL_AUTH_X", "http://example.org/feed", "only sent over https"},
		{"no url", "OL_AUTH_X", "", "only sent over https"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			err := ValidateAuthEnv(tt.env, tt.url)

			// Assert
			if tt.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("err = %v, want one containing %q", err, tt.wantErr)
			}
		})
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
