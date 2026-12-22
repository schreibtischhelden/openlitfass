package sources

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/model"
)

type stubSource struct {
	name string
	fn   func() []model.Event
}

func (s stubSource) Name() string { return s.name }

func (s stubSource) Fetch(context.Context) ([]model.Event, error) { return s.fn(), nil }

func TestPanicRecoveryLogsStackAndKeepsErrorShort(t *testing.T) {
	// Arrange
	var buf bytes.Buffer
	logger := logging.New(&buf, logging.FormatText, logging.LevelDebug)
	bad := withPanicRecovery(stubSource{name: "bad", fn: func() []model.Event {
		var s []model.Event
		_ = s[3]
		return nil
	}}, logger)
	good := withPanicRecovery(stubSource{name: "good", fn: func() []model.Event { return []model.Event{{}} }}, logger)

	// Act
	_, badErr := bad.Fetch(context.Background())
	goodEvents, goodErr := good.Fetch(context.Background())

	// Assert
	if badErr == nil || !strings.HasPrefix(badErr.Error(), "panic: runtime error: index out of range") || strings.Contains(badErr.Error(), "\n") {
		t.Errorf("err = %v, want a one-line panic message", badErr)
	}
	out := buf.String()
	if strings.Count(out, `level=ERROR msg="source panicked" source=bad`) != 1 || !strings.Contains(out, "goroutine") {
		t.Errorf("log lacks one error line with a stack: %q", out)
	}
	if goodErr != nil || len(goodEvents) != 1 {
		t.Errorf("other source affected: %v, %d events", goodErr, len(goodEvents))
	}
}
