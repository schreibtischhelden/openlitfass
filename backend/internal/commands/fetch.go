package commands

import (
	"context"
	"errors"
	"flag"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"openlitfass/backend/internal/app"
	"openlitfass/backend/internal/cli"
	"openlitfass/backend/internal/httpfetch"
	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/settings"
	"openlitfass/backend/internal/sources"
	"openlitfass/backend/internal/update"
)

// Fetch is the command fetch (see cmd/fetch).
func Fetch(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("fetch", flag.ContinueOnError)
	setLogFlags := cli.LogFlags(fs)
	setDaysAhead := daysAheadFlag(fs)
	setDefaultDuration := defaultDurationFlag(fs)
	setShowEstimatedEnd := showEstimatedEndFlag(fs)
	setDurations := durationFlags(fs)
	if done, code := cli.Parse(fs, "Runs every source of an openLitfass instance and writes its data/ directory.", "fetch [-log-format FORMAT] [-log-level LEVEL] [-days-ahead N] [-default-duration MINUTES] [-show-estimated-end] [-duration-step MINUTES] [-duration-extra MINUTES] [INSTANCE_DIR]", args, stdout, stderr); done {
		return code
	}
	var flags settings.Flags
	setLogFlags(&flags)
	setDaysAhead(&flags)
	setDefaultDuration(&flags)
	setShowEstimatedEnd(&flags)
	setDurations(&flags)

	l, code, ok := load(fs.Args(), flags, stderr)
	if !ok {
		return code
	}
	inst, logger := l.inst, l.logger
	logger.Info("instance loaded", slog.String("instance", inst.Config.Name), slog.String("dir", inst.Dir), slog.String("timezone", inst.Location.String()))
	cli.LogSettings(logger, l.settings)

	// SIGTERM or SIGINT (a cancelled CI job, Ctrl-C) cancels the run, which
	// then writes nothing; a second signal ends the process at once.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		stop()
	}()

	res, err := app.Fetch(ctx, httpfetch.New(), inst, l.settings.Fetch(), time.Now, logger)
	if errors.Is(err, sources.ErrShutdown) {
		logger.Info("fetch cancelled, nothing written", logging.Err(err))
		return 130
	}
	update.Check(ctx, logger)
	if err != nil {
		logger.Error("fetch failed", logging.Err(err))
		return 1
	}
	if !res.Written && len(res.Failed) > 0 {
		return 1
	}
	return cli.ExitOK
}
