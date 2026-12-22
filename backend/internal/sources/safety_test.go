package sources

import (
	"bytes"
	"context"
	"log"
	"strings"
	"testing"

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
	prev := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev) })
	bad := withPanicRecovery(stubSource{name: "bad", fn: func() []model.Event {
		var s []model.Event
		_ = s[3]
		return nil
	}})
	good := withPanicRecovery(stubSource{name: "good", fn: func() []model.Event { return []model.Event{{}} }})

	// Act
	_, badErr := bad.Fetch(context.Background())
	goodEvents, goodErr := good.Fetch(context.Background())

	// Assert
	if badErr == nil || !strings.HasPrefix(badErr.Error(), "panic: runtime error: index out of range") || strings.Contains(badErr.Error(), "\n") {
		t.Errorf("err = %v, want a one-line panic message", badErr)
	}
	out := buf.String()
	if strings.Count(out, "error: source \"bad\" panicked") != 1 || !strings.Contains(out, "goroutine") {
		t.Errorf("log lacks one error line with a stack: %q", out)
	}
	if goodErr != nil || len(goodEvents) != 1 {
		t.Errorf("other source affected: %v, %d events", goodErr, len(goodEvents))
	}
}
