package instance

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckSchema(t *testing.T) {
	const migrate, update, invalid = "migrates the instance in memory on every run; migrate its files with the config UI at https://config.openlitfass.org", "update the openLitfass image", "must be a version"
	for name, tt := range map[string]struct {
		field, core string
		want        []string // parts of the message; none: the instance passes
	}{
		"missing":                 {``, "0.16.0", []string{"missing, which counts as 0.15.0", "works with 0.16.0", migrate}},
		"null":                    {`,"schemaVersion":null`, "dev", []string{"missing", migrate}},
		"older":                   {`,"schemaVersion":"0.15.0"`, "0.16.0", []string{"is 0.15.0", "works with 0.16.0", migrate}},
		"compared as numbers":     {`,"schemaVersion":"0.9.0"`, "0.16.0", []string{"is 0.9.0", migrate}},
		"equal":                   {`,"schemaVersion":"0.16.0"`, "0.16.0", nil},
		"equal on a dev build":    {`,"schemaVersion":"0.16.0"`, "dev", nil},
		"equal on a candidate":    {`,"schemaVersion":"0.16.0"`, "v0.16.0-rc.1", nil},
		"older than a later core": {`,"schemaVersion":"0.16.0"`, "0.18.2", nil},
		"up to the core version":  {`,"schemaVersion":"0.17.0"`, "0.17.0", nil},
		"newer":                   {`,"schemaVersion":"0.17.0"`, "0.16.3", []string{"is 0.17.0", "up to 0.16.3", update}},
		"newer on a main build":   {`,"schemaVersion":"0.17.0"`, "main", []string{"is 0.17.0", "up to 0.16.0", update}},
		"not a version":           {`,"schemaVersion":"0.16"`, "dev", []string{invalid, `"0.16"`}},
		"not a string":            {`,"schemaVersion":16`, "dev", []string{invalid, "not 16"}},
		"empty":                   {`,"schemaVersion":""`, "dev", []string{invalid}},
	} {
		t.Run(name, func(t *testing.T) {
			// Arrange
			dir := writeInstance(t, `{"name":"Kiez"`+tt.field+`}`)

			// Act
			err := CheckSchema(dir, tt.core)

			// Assert
			if tt.want == nil {
				if err != nil {
					t.Fatalf("err = %v, want none", err)
				}
				return
			}
			checkSchemaError(t, err, tt.want, outdatedVersions[name])
		})
	}
}

// checkSchemaError checks that err is a SchemaError whose message contains
// every part of want and that is Outdated with version if that is set.
func checkSchemaError(t *testing.T, err error, want []string, version string) {
	t.Helper()
	var schema *SchemaError
	if !errors.As(err, &schema) {
		t.Fatalf("err = %v, want a *SchemaError", err)
	}
	for _, part := range want {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("err = %q, want it to contain %q", err, part)
		}
	}
	if schema.Version != version || schema.Outdated() != (version != "") {
		t.Errorf("Version, Outdated = %q, %v; want %q", schema.Version, schema.Outdated(), version)
	}
}

// outdatedVersions are the versions TestCheckSchema reports as outdated, by
// case; the core migrates from them.
var outdatedVersions = map[string]string{
	"missing":             "0.15.0",
	"null":                "0.15.0",
	"older":               "0.15.0",
	"compared as numbers": "0.9.0",
}

func TestCheckSchemaLeavesUnreadableFilesToLoad(t *testing.T) {
	for name, dir := range map[string]string{
		"no file":  filepath.Join(t.TempDir(), "missing"),
		"not JSON": writeInstance(t, `{`),
		"an array": writeInstance(t, `[]`),
	} {
		t.Run(name, func(t *testing.T) {
			// Act
			err := CheckSchema(dir, "dev")

			// Assert
			if err != nil {
				t.Errorf("err = %v, want none", err)
			}
		})
	}
}

// The example instance is the template for new instances, so it has to be on
// the schema the core needs.
func TestExampleInstanceHasCurrentSchema(t *testing.T) {
	// Arrange
	dir := filepath.Join("..", "..", "..", "example-instance")

	// Act
	err := CheckSchema(dir, "dev")

	// Assert
	if err != nil {
		t.Error(err)
	}
}
