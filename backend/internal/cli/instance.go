package cli

import (
	"errors"
	"log"
	"os"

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

// FatalInstance logs the error of instance.Load and exits with
// InstanceExitCode.
func FatalInstance(err error) {
	log.Printf("error: load instance: %v", err)
	os.Exit(InstanceExitCode(err))
}
