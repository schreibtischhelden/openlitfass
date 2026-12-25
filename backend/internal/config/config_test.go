package config

import (
	"bytes"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openlitfass/backend/internal/strictjson"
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
		"other.json":       `{"type":"ical","url":"https://musterstadt.test/cal.ics"}`,
		"musterstadt.json": "",
		"broken.json":      `{"type":`,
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
	if got, want := strings.Join(names, ","), "broken,musterstadt,unreadable"; got != want {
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
	_, errHTTP := parseSource([]byte(`{"type":"ical","url":"http://musterstadt.test/cal.ics","authEnv":"OL_AUTH_X"}`))
	c, errOK := parseSource([]byte(`{"type":"ical","url":"https://musterstadt.test/cal.ics","authEnv":"OL_AUTH_X"}`))

	// Assert
	if errHTTP == nil {
		t.Error("a source with authEnv and an http url was accepted")
	}
	if errOK != nil || c.AuthEnv != "OL_AUTH_X" {
		t.Errorf("authEnv, err = %q, %v", c.AuthEnv, errOK)
	}
}

func TestParseSourceRefusesUnknownFields(t *testing.T) {
	for name, tc := range map[string]struct{ body, field string }{
		"top level":     {`{"type":"ical","url":"https://musterstadt.test/a.ics","auth_env":"OL_AUTH_X"}`, `"auth_env"`},
		"typo":          {`{"type":"ical","url":"https://musterstadt.test/a.ics","disabld":true}`, `"disabld"`},
		"in extract":    {`{"type":"html","url":"https://musterstadt.test/","extract":{"title":{"selector":"h2","atr":"href"}}}`, `"extract.title.atr"`},
		"in mapping":    {`{"type":"json","url":"https://musterstadt.test/","mapping":{"title":{"paht":"name"}}}`, `"mapping.title.paht"`},
		"in a step":     {`{"type":"json","url":"https://musterstadt.test/","steps":[{"url":"https://musterstadt.test/a","colect":{}}]}`, `"steps[0].colect"`},
		"in the status": {`{"type":"ical","url":"https://musterstadt.test/a.ics","status":{"lastAttempt":"x","lastSucces":"y"}}`, `"status.lastSucces"`},
	} {
		_, err := parseSource([]byte(tc.body))
		var unknown *strictjson.Error
		if !errors.As(err, &unknown) || !strings.Contains(err.Error(), tc.field) {
			t.Errorf("%s: err = %v, want an unknown field error naming %s", name, err, tc.field)
		}
	}
}

func TestParseSourceUnknownFieldsInPresetUse(t *testing.T) {
	// The file's own fields and the fields it sets on top of the preset are
	// checked; the shipped presets themselves too.
	if _, err := parseSource([]byte(`{"preset":"infomax","params":{"host":"h.example","permalink":"p","widgetToken":"t"},"disabld":true}`)); err == nil || !strings.Contains(err.Error(), `"disabld"`) {
		t.Errorf("err = %v, want an unknown field error", err)
	}
	presets, err := Presets()
	if err != nil || len(presets) == 0 {
		t.Fatalf("Presets: %v", err)
	}
	for _, p := range presets {
		if err := strictjson.Check(p.Source, &Source{}); err != nil {
			t.Errorf("preset %s: %v", p.Name, err)
		}
	}
}

func TestLoadDirSkipsSourceWithUnknownField(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	files := map[string]string{
		"typo.json":  `{"type":"ical","url":"https://musterstadt.test/a.ics","auth_env":"OL_AUTH_X"}`,
		"fine.json":  `{"type":"ical","url":"https://musterstadt.test/b.ics"}`,
		"fixed.json": `{"type":"ical","url":"https://musterstadt.test/c.ics","authEnv":"OL_AUTH_X"}`,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Act
	l, err := LoadDir(dir)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Configs) != 2 || len(l.Skipped) != 1 || l.Skipped[0].Name != "typo" {
		t.Fatalf("configs = %d, skipped = %+v; want the typo source skipped", len(l.Configs), l.Skipped)
	}
	if !strings.Contains(l.Skipped[0].Err.Error(), `unknown field "auth_env"`) {
		t.Errorf("err = %v", l.Skipped[0].Err)
	}
}

func TestExampleSourcesHaveNoUnknownFields(t *testing.T) {
	files, err := filepath.Glob("../../../example-instance/sources/*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no example sources found: %v", err)
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := parseSource(data); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
}
