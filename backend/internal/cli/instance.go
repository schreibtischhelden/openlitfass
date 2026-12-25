package cli

import (
	"errors"

	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/strictjson"
)

// InstanceExitCode is the exit code for an instance.CheckSchema or
// instance.Load error: ExitUsage for a schemaVersion that does not fit and
// for unknown fields in instance.json (configuration errors, like an
// invalid setting), 1 for anything else. An outdated schemaVersion does not
// stop the core (the instance is migrated in memory), so it is not one.
func InstanceExitCode(err error) int {
	var schema *instance.SchemaError
	var unknown *strictjson.Error
	if errors.As(err, &unknown) || errors.As(err, &schema) && !schema.Outdated() {
		return ExitUsage
	}
	return 1
}
