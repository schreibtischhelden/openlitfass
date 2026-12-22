package cli

import (
	"errors"
	"fmt"
	"testing"

	"openlitfass/backend/internal/strictjson"
)

func TestInstanceExitCode(t *testing.T) {
	unknown := fmt.Errorf("instance.json: %w", &strictjson.Error{Fields: []string{"nme"}})
	if got := InstanceExitCode(unknown); got != ExitUsage {
		t.Errorf("unknown field: exit %d, want %d", got, ExitUsage)
	}
	if got := InstanceExitCode(errors.New("read instance.json: not found")); got != 1 {
		t.Errorf("other error: exit %d, want 1", got)
	}
}
