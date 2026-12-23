// Command fetch runs every source configured in an instance directory and
// writes <instance>/data/events.json, categories.json and sources.json (see
// internal/app.Fetch). Intended for CI workflows; `serve` does the same on
// a schedule. Works the same locally:
//
//	go run ./cmd/fetch [-version] [-log-format text|json] [-log-level LEVEL] ../path/to/instance     (or $OL_INSTANCE_DIR, else ".")
//
// $OL_FETCH_TIMEOUT, $OL_HTTP_CACHE, $OL_USER_AGENT_CONTACT,
// $OL_ALLOW_PRIVATE_ADDRESSES and $OL_MAX_EVENTS_PER_SOURCE override
// the same settings in instance.json (see settings.Resolve).
// -log-format and -log-level ($OL_LOG_FORMAT, $OL_LOG_LEVEL, instance.json
// logFormat and logLevel) set the format and the lowest level of the log on
// stderr.
//
// Exit code 1 if nothing could be written because sources failed; 0 for a
// fresh instance without sources.
// Exit code 130, writing nothing, if SIGTERM or SIGINT cancelled the run.
package main

import (
	"os"

	"openlitfass/backend/internal/commands"
)

func main() {
	os.Exit(commands.Fetch(os.Args[1:], os.Stdout, os.Stderr))
}
