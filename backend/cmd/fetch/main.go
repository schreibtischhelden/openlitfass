// Command fetch runs every source configured in an instance directory and
// writes <instance>/data/events.json, categories.json and sources.json (see
// internal/app.Fetch). Intended for CI workflows; `serve` does the same on
// a schedule. Works the same locally:
//
//	go run ./cmd/fetch ../path/to/instance     (or $OL_INSTANCE_DIR, else ".")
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
	"log"
	"os"
	"time"

	"openlitfass/backend/internal/app"
	"openlitfass/backend/internal/httpfetch"
	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/settings"
	"openlitfass/backend/internal/update"
)

func main() {
	inst, err := instance.Load(instance.Dir(os.Args[1:]))
	if err != nil {
		log.Fatalf("load instance: %v", err)
	}
	log.Printf("instance %q (%s), timezone %s", inst.Config.Name, inst.Dir, inst.Location)
	resolved := settings.ResolveSettings(inst.Config, settings.Flags{})
	log.Printf("settings: %s", resolved)

	res, err := app.Fetch(context.Background(), httpfetch.New(), inst, resolved.Fetch(), time.Now)
	update.CheckForUpdate(context.Background())
	if err != nil {
		log.Fatal(err)
	}
	if !res.Written && len(res.Failed) > 0 {
		os.Exit(1)
	}
}
