// Package cli holds the command-line handling shared by the commands in
// cmd/: -version and -h behave the same everywhere, and a bad flag exits 2.
package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"

	"openlitfass/backend/internal/settings"
)

// Exit codes of Parse.
const (
	ExitOK    = 0
	ExitUsage = 2
)

// Parse parses args into fs, which the caller has filled with the
// command's flags. It adds -version and handles -h/-help.
//
//   - -version prints settings.VersionString to stdout; done is true, code 0.
//   - -h or -help prints the usage to stdout; done is true, code 0.
//   - A parse error prints the error and the usage to stderr; done is true,
//     code 2.
//   - So does a second positional argument: every command takes at most
//     INSTANCE_DIR, and flag stops reading options at the first one.
//   - Otherwise done is false and the command runs with fs.Args().
//
// usage is the synopsis (without "Usage:"), summary one line on what the
// command does.
//
//nolint:revive // existing code over the size and complexity limits, reduced on its next change (#238)
func Parse(fs *flag.FlagSet, summary, usage string, args []string, stdout, stderr io.Writer) (done bool, code int) {
	fs.Init(fs.Name(), flag.ContinueOnError) // flag.CommandLine would exit on its own
	showVersion := fs.Bool("version", false, "print the version and exit")
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}

	help := func(w io.Writer) {
		fmt.Fprintf(w, "%s\n\nUsage:\n  %s\n\nOptions:\n", summary, usage)
		fs.SetOutput(w)
		fs.PrintDefaults()
		fs.SetOutput(io.Discard)
		fmt.Fprintln(w, "\nMost options also read an OL_ environment variable; see https://docs.openlitfass.org/")
	}

	err := fs.Parse(args)
	switch {
	case errors.Is(err, flag.ErrHelp):
		help(stdout)
		return true, ExitOK
	case err != nil:
		fmt.Fprintf(stderr, "%v\n\n", err)
		help(stderr)
		return true, ExitUsage
	case *showVersion:
		fmt.Fprintln(stdout, settings.VersionString())
		return true, ExitOK
	case fs.NArg() > 1:
		fmt.Fprintf(stderr, "unexpected argument %q: options go before INSTANCE_DIR\n\n", fs.Arg(1))
		help(stderr)
		return true, ExitUsage
	}
	return false, ExitOK
}
