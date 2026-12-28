// Package commands holds the commands fetch, build-site, serve and address-index. Each one
// takes its arguments without the program name and returns the exit code, so
// that the binaries in cmd/ only pass on os.Args. Main selects the command
// for the multi-call binary cmd/openlitfass.
package commands

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	_ "time/tzdata" // the IANA zone database, for minimal images without tzdata

	"openlitfass/backend/internal/cli"
	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/logging"
	"openlitfass/backend/internal/settings"
)

const usage = `Runs one of the openLitfass commands.

Usage:
  openlitfass COMMAND [OPTIONS] [INSTANCE_DIR]

Commands:
  fetch          run every source of an instance and write its data/ directory
  build-site     assemble the static site of an instance
  serve          serve an instance and refresh it on an interval
  address-index  make the address index of an instance from OpenStreetMap data

openlitfass COMMAND -h lists the options of a command. Called as fetch,
build-site or serve (for example through a symlink), it runs that command.
`

// Main runs the command that argv selects (see selectCommand) and returns
// its exit code. argv includes the program name, like os.Args.
func Main(argv []string, stdout, stderr io.Writer) int {
	name, args := selectCommand(argv)
	switch name {
	case "fetch":
		return Fetch(args, stdout, stderr)
	case "build-site":
		return BuildSite(args, stdout, stderr)
	case "serve":
		return Serve(args, stdout, stderr)
	case "address-index":
		return AddressIndex(args, os.Stdin, stdout, stderr)
	case "-h", "-help", "--help":
		fmt.Fprint(stdout, usage)
		return cli.ExitOK
	case "-version", "--version":
		fmt.Fprintln(stdout, settings.VersionString())
		return cli.ExitOK
	case "":
		fmt.Fprintf(stderr, "no command given\n\n%s", usage)
	default:
		fmt.Fprintf(stderr, "unknown command: %s\n\n%s", name, usage)
	}
	return cli.ExitUsage
}

// selectCommand returns the command to run and its arguments: the name the
// program was called by if that is a command, else the first argument
// ("" if there is none).
func selectCommand(argv []string) (name string, args []string) {
	if len(argv) == 0 {
		return "", nil
	}
	switch called := strings.TrimSuffix(filepath.Base(argv[0]), ".exe"); called {
	case "fetch", "build-site", "serve":
		return called, argv[1:]
	}
	if len(argv) == 1 {
		return "", nil
	}
	return argv[1], argv[2:]
}

// loaded is an instance with its resolved settings and the logger they
// configure.
type loaded struct {
	inst     instance.Instance
	settings settings.Settings
	logger   *slog.Logger
}

// load reads the instance named by args and resolves its settings. If that
// fails, it reports the error on stderr and returns ok false and the exit
// code.
func load(args []string, flags settings.Flags, stderr io.Writer) (l loaded, code int, ok bool) {
	dir := instance.Dir(args)
	// The schema check comes first: an instance in another format may hold
	// fields that Load rejects, and its version is what to report then.
	// An older instance still runs, migrated in memory, but every run logs
	// it as an error until its files are migrated.
	err := instance.CheckSchema(dir, settings.Version)
	var outdated *instance.SchemaError
	if !errors.As(err, &outdated) || !outdated.Outdated() {
		outdated = nil
	}
	var inst instance.Instance
	if err == nil || outdated != nil {
		inst, err = instance.Load(dir)
	}
	if err != nil {
		early := settings.EarlyLogger(stderr, flags)
		if outdated != nil {
			early.Error(outdatedMessage, logging.Err(outdated))
		}
		early.Error("instance not loaded", logging.Err(err))
		return loaded{}, cli.InstanceExitCode(err), false
	}
	if outdated != nil {
		inst = inst.Migrate(outdated.Version)
	}
	resolved, err := settings.Resolve(inst.Config, flags)
	if err != nil {
		return loaded{}, invalidSettings(stderr, err), false
	}
	logger := cli.StartLogging(resolved, stderr)
	if outdated != nil {
		logger.Error(outdatedMessage, logging.Err(outdated))
	}
	return loaded{inst: inst, settings: resolved, logger: logger}, cli.ExitOK, true
}

// daysAheadFlag adds -days-ahead to fs. Once fs is parsed, set copies it
// into f when it was given.
func daysAheadFlag(fs *flag.FlagSet) (set func(f *settings.Flags)) {
	days := fs.Int("days-ahead", 0, "days ahead to keep events of sources without daysAhead (default: $OL_DAYS_AHEAD, else instance.json daysAhead, else no limit)")
	return func(f *settings.Flags) {
		fs.Visit(func(fl *flag.Flag) {
			if fl.Name == "days-ahead" {
				f.DaysAhead = days
			}
		})
	}
}

// defaultDurationFlag adds -default-duration to fs, like daysAheadFlag.
func defaultDurationFlag(fs *flag.FlagSet) (set func(f *settings.Flags)) {
	minutes := fs.Int("default-duration", 0, "minutes an event without an end is taken to last (default: $OL_DEFAULT_DURATION, else instance.json defaultDuration, else none)")
	return func(f *settings.Flags) {
		fs.Visit(func(fl *flag.Flag) {
			if fl.Name == "default-duration" {
				f.DefaultDuration = minutes
			}
		})
	}
}

// showEstimatedEndFlag adds -show-estimated-end to fs, like daysAheadFlag.
func showEstimatedEndFlag(fs *flag.FlagSet) (set func(f *settings.Flags)) {
	show := fs.Bool("show-estimated-end", false, "show the estimated end of events without one (default: $OL_SHOW_ESTIMATED_END, else instance.json showEstimatedEnd, else off)")
	return func(f *settings.Flags) {
		fs.Visit(func(fl *flag.Flag) {
			if fl.Name == "show-estimated-end" {
				f.ShowEstimatedEnd = show
			}
		})
	}
}

// durationFlags adds -duration-step and -duration-extra to fs, like
// daysAheadFlag.
func durationFlags(fs *flag.FlagSet) (set func(f *settings.Flags)) {
	step := fs.Int("duration-step", 0, "minutes assumed durations are rounded up to, 0 = not rounded (default: $OL_DURATION_STEP, else instance.json durationStep, else 15)")
	extra := fs.Int("duration-extra", 0, "minutes added to durations read from a source (default: $OL_DURATION_EXTRA, else instance.json durationExtra, else 0)")
	return func(f *settings.Flags) {
		fs.Visit(func(fl *flag.Flag) {
			switch fl.Name {
			case "duration-step":
				f.DurationStep = step
			case "duration-extra":
				f.DurationExtra = extra
			}
		})
	}
}

// outdatedMessage is logged on every run with an instance older than
// instance.MinSchemaVersion.
const outdatedMessage = "instance in an outdated format, migrated in memory"

// invalidSettings reports err on stderr and returns the exit code for it.
func invalidSettings(stderr io.Writer, err error) int {
	fmt.Fprintf(stderr, "invalid settings:\n%v\n", err)
	return cli.ExitUsage
}
