package instance

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// MinSchemaVersion is the format this core works with. A release that changes
// the format of an instance (instance.json, sources/, categories.json,
// places.json, inbox/ or the theme) raises it to its own version and adds a
// step to migrationSteps. An older instance still runs: the core migrates it
// in memory (Instance.Migrate) and logs an error on every run, while the
// config UI migrates the files.
const MinSchemaVersion = "0.16.0"

// unversionedSchema is the schemaVersion of an instance.json without one.
const unversionedSchema = "0.15.0"

const configUIURL = "https://config.openlitfass.org"

// SchemaError says that an instance's schemaVersion does not fit this core.
type SchemaError struct {
	msg string
	// Version is the schemaVersion found, set if Outdated.
	Version string
}

func (e *SchemaError) Error() string { return e.msg }

// Outdated reports whether the instance is older than MinSchemaVersion: the
// core migrates it in memory with Instance.Migrate(e.Version) and keeps
// running. Any other SchemaError stops the core.
func (e *SchemaError) Outdated() bool { return e.Version != "" }

// CheckSchema compares the schemaVersion in <dir>/instance.json with what the
// core running as coreVersion understands: from MinSchemaVersion up to the
// newer of MinSchemaVersion and coreVersion (builds without a release version,
// such as "dev" or "main", count as MinSchemaVersion). An older version gives
// a SchemaError that is Outdated; a newer or invalid one, any other.
//
// Call it before Load: an instance in another format may hold fields that Load
// rejects, and its version is the reason to report then. A file that cannot be
// read or is not a JSON object passes, so that Load reports it.
func CheckSchema(dir, coreVersion string) error {
	path := filepath.Join(dir, "instance.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil {
		return nil
	}
	var c struct {
		SchemaVersion any `json:"schemaVersion"`
	}
	if json.Unmarshal(data, &c) != nil {
		return nil
	}

	text, shown := unversionedSchema, "missing, which counts as "+unversionedSchema
	if c.SchemaVersion != nil {
		s, isString := c.SchemaVersion.(string)
		if !isString {
			return invalidSchema(path, c.SchemaVersion)
		}
		text, shown = s, s
	}
	got, ok := parseVersion(text)
	if !ok {
		return invalidSchema(path, c.SchemaVersion)
	}

	lowest, _ := parseVersion(MinSchemaVersion)
	if slices.Compare(got[:], lowest[:]) < 0 {
		return &SchemaError{msg: fmt.Sprintf(`%s: "schemaVersion" is %s, but this openLitfass works with %s or later: it migrates the instance in memory on every run; migrate its files with the config UI at %s`,
			path, shown, MinSchemaVersion, configUIURL), Version: text}
	}
	highest, newest := lowest, MinSchemaVersion
	release, _, _ := strings.Cut(strings.TrimPrefix(coreVersion, "v"), "-")
	if core, ok := parseVersion(release); ok && slices.Compare(core[:], lowest[:]) > 0 {
		highest, newest = core, release
	}
	if slices.Compare(got[:], highest[:]) > 0 {
		return &SchemaError{msg: fmt.Sprintf(`%s: "schemaVersion" is %s, newer than this openLitfass understands (up to %s): update the openLitfass image`,
			path, shown, newest)}
	}
	return nil
}

func invalidSchema(path string, value any) error {
	quoted, err := json.Marshal(value)
	if err != nil {
		quoted = []byte("unreadable")
	}
	return &SchemaError{msg: fmt.Sprintf(`%s: "schemaVersion" must be a version such as %q, not %s`, path, MinSchemaVersion, quoted)}
}

// parseVersion reads a version MAJOR.MINOR.PATCH.
func parseVersion(s string) (v [3]int, ok bool) {
	parts := strings.Split(s, ".")
	if len(parts) != len(v) {
		return v, false
	}
	for i, part := range parts {
		n, err := strconv.ParseUint(part, 10, 31)
		if err != nil {
			return v, false
		}
		v[i] = int(n)
	}
	return v, true
}
