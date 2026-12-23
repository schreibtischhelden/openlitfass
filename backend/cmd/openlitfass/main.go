// Command openlitfass is fetch, build-site and serve in one binary, the one
// the container image ships. It runs the command it is called as (argv[0],
// a symlink in the image) or the one named by its first argument:
//
//	openlitfass fetch|build-site|serve [OPTIONS] [INSTANCE_DIR]
//
// The commands and their options are documented in cmd/fetch,
// cmd/build-site and cmd/serve, which build each of them on its own for
// local development.
package main

import (
	"os"

	"openlitfass/backend/internal/commands"
)

func main() {
	os.Exit(commands.Main(os.Args, os.Stdout, os.Stderr))
}
