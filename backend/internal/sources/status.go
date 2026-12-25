package sources

import (
	"context"
	"log/slog"
	"sync"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/model"
)

// withStatusTracking wraps inner so that every Fetch attempt - success or
// failure - is written back into the source's own config file at path via
// config.RecordAttempt. This is what makes a silently-broken source (a
// website redesign breaking our mapping, a moved feed URL, ...) visible
// directly in the source file itself (lastAttempt/lastSuccess/lastError)
// instead of only in a CI log that scrolls away, and lets that same file be
// hand-edited (see "disabled") to turn the source off without deleting it.
//
// It's the outermost wrapper (see All()) so it records the final outcome
// after common filters, timeout and panic recovery have all had a chance to
// run - a timeout or a recovered panic is exactly the kind of failure this
// is meant to surface.
func withStatusTracking(inner Source, path string, statuses *StatusLog, translations *TranslationLog, l *slog.Logger) Source {
	return &statusTrackingSource{inner: inner, path: path, statuses: statuses, translations: translations, log: logging.OrDiscard(l)}
}

type statusTrackingSource struct {
	inner        Source
	path         string
	statuses     *StatusLog
	translations *TranslationLog
	log          *slog.Logger
}

func (s *statusTrackingSource) Name() string { return s.inner.Name() }

func (s *statusTrackingSource) Fetch(ctx context.Context) ([]model.Event, error) {
	events, err := s.inner.Fetch(ctx)
	if Interrupted(ctx) {
		// The process is stopping: "context canceled" is no statement
		// about the source, so its file stays as it is.
		return events, err
	}
	st, recordErr := config.RecordAttempt(s.path, err, s.translations.errorsOf(s.Name()))
	if recordErr == nil {
		s.statuses.record(s.path, st)
	} else {
		// Failing to write status is never fatal for the run itself - the
		// fetched events (or the original fetch error) still take
		// precedence. Just log it so a broken/read-only source file is
		// still noticed.
		s.log.Error("recording source status failed", slog.String("source", s.Name()), slog.String("file", s.path), logging.Err(recordErr))
	}
	return events, err
}

// StatusLog collects the statuses the sources of one run wrote back into
// their files, by file path, so the caller knows this run's lastSuccess
// without reading the files again. Safe for concurrent use.
type StatusLog struct {
	mu       sync.Mutex
	statuses map[string]config.SourceStatus
}

func (l *StatusLog) record(path string, st config.SourceStatus) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.statuses == nil {
		l.statuses = map[string]config.SourceStatus{}
	}
	l.statuses[path] = st
}

// Status returns the status recorded for the source file at path.
func (l *StatusLog) Status(path string) (config.SourceStatus, bool) {
	if l == nil {
		return config.SourceStatus{}, false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	st, ok := l.statuses[path]
	return st, ok
}
