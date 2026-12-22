package cli

import (
	"errors"
	"log/slog"
	"os"

	"openlitfass/backend/internal/logging"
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

// FatalInstance logs the error of instance.Load on l and exits with
// InstanceExitCode.
func FatalInstance(l *slog.Logger, err error) {
	logging.OrDiscard(l).Error("instance not loaded", logging.Err(err))
	os.Exit(InstanceExitCode(err))
}
