// Command fetch runs every source configured in an instance directory and
// writes <instance>/data/events.json, categories.json and sources.json (see
// internal/app.Fetch). Intended for CI workflows; `serve` does the same on
// a schedule. Works the same locally:
//
//	go run ./cmd/fetch [-version] ../path/to/instance     (or $OL_INSTANCE_DIR, else ".")
//
// $OL_FETCH_TIMEOUT, $OL_HTTP_CACHE, $OL_USER_AGENT_CONTACT,
// $OL_ALLOW_PRIVATE_ADDRESSES and $OL_MAX_EVENTS_PER_SOURCE override
// the same settings in instance.json (see settings.ResolveSettings).
//
// Exit code 1 if nothing could be written because sources failed; 0 for a
// fresh instance without sources.
package main

import (
	"context"
	"flag"
	"log"
	"os"
	"time"

	"openlitfass/backend/internal/app"
	"openlitfass/backend/internal/cli"
	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/settings"
	"openlitfass/backend/internal/update"
)

func main() {
	fs := flag.NewFlagSet("fetch", flag.ContinueOnError)
	if done, code := cli.Parse(fs, "Runs every source of an openLitfass instance and writes its data/ directory.", "fetch [INSTANCE_DIR]", os.Args[1:], os.Stdout, os.Stderr); done {
		os.Exit(code)
	}

	inst, err := instance.Load(instance.Dir(fs.Args()))
	if err != nil {
		log.Fatalf("load instance: %v", err)
	}
	log.Printf("instance %q (%s), timezone %s", inst.Config.Name, inst.Dir, inst.Location)
	resolved := settings.ResolveSettings(inst.Config, settings.Flags{})
	log.Printf("settings: %s", resolved)

	res, err := app.Fetch(context.Background(), inst, resolved.Fetch(), time.Now)
	update.CheckForUpdate(context.Background())
	if err != nil {
		log.Fatal(err)
	}
	if !res.Written && len(res.Failed) > 0 {
		os.Exit(1)
	}
}
