package cli

import (
	"errors"

	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/strictjson"
)

// InstanceExitCode is the exit code for an instance.CheckSchema or
// instance.Load error: ExitUsage for a schemaVersion that does not fit and
// for unknown fields in instance.json (configuration errors, like an
// invalid setting), 1 for anything else.
func InstanceExitCode(err error) int {
	var schema *instance.SchemaError
	var unknown *strictjson.Error
	if errors.As(err, &unknown) || errors.As(err, &schema) {
		return ExitUsage
	}
	return 1
}
