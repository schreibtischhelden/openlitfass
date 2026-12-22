package sources

import (
	"context"
	"errors"
)

// ErrShutdown is the cause (context.Cause) of a run context that was
// cancelled because the process is stopping (SIGTERM, SIGINT), as opposed
// to a time limit running out. Such a run writes nothing: no data, no
// source status.
var ErrShutdown = errors.New("shutting down")

// Interrupted reports whether ctx was cancelled by a shutdown.
func Interrupted(ctx context.Context) bool {
	return errors.Is(context.Cause(ctx), ErrShutdown)
}
