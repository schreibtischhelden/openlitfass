package cli

import (
	"errors"

	"openlitfass/backend/internal/strictjson"
)

// InstanceExitCode is the exit code for an instance.Load error: ExitUsage
// for unknown fields in instance.json (a configuration error, like an
// invalid setting), 1 for anything else.
func InstanceExitCode(err error) int {
	var unknown *strictjson.Error
	if errors.As(err, &unknown) {
		return ExitUsage
	}
	return 1
}
