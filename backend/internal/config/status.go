package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"openlitfass/backend/internal/atomicfile"
)

// SourceStatus records the outcome of the most recent fetch attempts for a
// source, written back into the source's own config file (see
// RecordAttempt) rather than a separate report file - so the error and the
// URL/mapping that produced it live in the same place.
type SourceStatus struct {
	// LastAttempt is when this source was last fetched at all, successful
	// or not.
	LastAttempt string `json:"lastAttempt,omitempty"`
	// LastSuccess is when this source last returned events without error.
	// Kept from the previous run if the most recent attempt failed, so you
	// can see both "when did it last work" and "when did it last try".
	LastSuccess string `json:"lastSuccess,omitempty"`
	// LastError is the plain-text error from the most recent attempt (e.g.
	// "fetch https://...: unexpected status 404 Not Found", "timestamp too
	// short", "panic: ..."). Empty when the most recent attempt succeeded.
	LastError string `json:"lastError,omitempty"`
	// TranslationErrors are the errors of the most recent attempt per further
	// language ("translations"); they do not fail the source.
	TranslationErrors map[string]string `json:"translationErrors,omitempty"`
}

// RecordAttempt writes the outcome of a fetch attempt back into path's own
// JSON, updating only the "status" field, and returns the status it wrote.
// fetchErr is nil on success; translationErrs are the languages that failed, by
// language.
//
// It re-reads path fresh from disk rather than reusing an in-memory
// Source, so it never re-derives/writes a "name" that the file didn't
// already have (Load's filename-fallback is a runtime convenience, not
// something that should leak into the file on disk).
//
// This re-serializes the whole file via Source, so field order
// follows the Go struct's declared order (stable across runs, but not
// necessarily how a human originally formatted it), and any JSON keys not
// modeled by Source are dropped. Given the schema is the single
// source of truth for what a source file may contain, that's an accepted
// trade-off for keeping this simple.
func RecordAttempt(path string, fetchErr error, translationErrs map[string]string) (SourceStatus, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return SourceStatus{}, fmt.Errorf("read %s: %w", path, err)
	}
	var c Source
	if err := json.Unmarshal(data, &c); err != nil {
		return SourceStatus{}, fmt.Errorf("parse %s: %w", path, err)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	status := SourceStatus{LastAttempt: now, TranslationErrors: translationErrs}
	if c.Status != nil {
		status.LastSuccess = c.Status.LastSuccess
	}
	if fetchErr != nil {
		status.LastError = fetchErr.Error()
	} else {
		status.LastSuccess = now
	}
	c.Status = &status
	c.Path = "" // json:"-" anyway, but be explicit that it never gets written

	// No HTML escaping: source files are hand-written and may contain CSS
	// selectors ("div > p") and regexes ("<b>") that json.Marshal would
	// turn into > / <.
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(c); err != nil {
		return SourceStatus{}, fmt.Errorf("marshal %s: %w", path, err)
	}
	if err := atomicfile.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		return SourceStatus{}, fmt.Errorf("write %s: %w", path, err)
	}
	return status, nil
}
