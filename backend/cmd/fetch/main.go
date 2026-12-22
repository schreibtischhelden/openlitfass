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
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // the IANA zone database, for minimal images without tzdata

	"openlitfass/backend/internal/app"
	"openlitfass/backend/internal/cli"
	"openlitfass/backend/internal/httpfetch"
	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/settings"
	"openlitfass/backend/internal/sources"
	"openlitfass/backend/internal/update"
)

func main() {
	fs := flag.NewFlagSet("fetch", flag.ContinueOnError)
	setLogFlags := cli.LogFlags(fs)
	if done, code := cli.Parse(fs, "Runs every source of an openLitfass instance and writes its data/ directory.", "fetch [-log-format FORMAT] [-log-level LEVEL] [INSTANCE_DIR]", os.Args[1:], os.Stdout, os.Stderr); done {
		os.Exit(code)
	}
	var flags settings.Flags
	setLogFlags(&flags)

	inst, err := instance.Load(instance.Dir(fs.Args()))
	if err != nil {
		cli.FatalInstance(settings.EarlyLogger(os.Stderr, flags), err)
	}
	resolved, err := settings.Resolve(inst.Config, flags)
	if err != nil {
		fmt.Fprintf(os.Stderr, "invalid settings:\n%v\n", err)
		os.Exit(cli.ExitUsage)
	}
	logger := cli.StartLogging(resolved, os.Stderr)
	logger.Info("instance loaded", slog.String("instance", inst.Config.Name), slog.String("dir", inst.Dir), slog.String("timezone", inst.Location.String()))
	cli.LogSettings(logger, resolved)

	// SIGTERM or SIGINT (a cancelled CI job, Ctrl-C) cancels the run, which
	// then writes nothing; a second signal ends the process at once.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	go func() {
		<-ctx.Done()
		stop()
	}()

	res, err := app.Fetch(ctx, httpfetch.New(), inst, resolved.Fetch(), time.Now, logger)
	if errors.Is(err, sources.ErrShutdown) {
		logger.Info("fetch cancelled, nothing written", logging.Err(err))
		stop()
		os.Exit(130)
	}
	update.Check(ctx, logger)
	if err != nil {
		logger.Error("fetch failed", logging.Err(err))
		os.Exit(1)
	}
	if !res.Written && len(res.Failed) > 0 {
		os.Exit(1)
	}
}
