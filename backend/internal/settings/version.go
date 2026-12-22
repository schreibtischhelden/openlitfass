package settings

import "fmt"

// Build information, set at build time (Containerfile build arguments
// VERSION, COMMIT, COMMIT_TIME and BUILD_TIME):
//
//	go build -ldflags "-X openlitfass/backend/internal/settings.Version=… \
//	  -X openlitfass/backend/internal/settings.Commit=… \
//	  -X openlitfass/backend/internal/settings.CommitTime=… \
//	  -X openlitfass/backend/internal/settings.BuildTime=…"
//
// Without them (go run, local builds) the values stay "dev" and "unknown".
var (
	Version    = "dev"
	Commit     = "unknown"
	CommitTime = "unknown"
	BuildTime  = "unknown"
)

// shortCommitLen is the number of commit hash characters shown.
const shortCommitLen = 7

// VersionString is the one-line build description printed by -version and
// at the start of serve, e.g.
//
//	openLitfass v0.15.0 (commit 1a2b3c4, committed 2026-12-21T18:04:00Z, built 2026-12-22T09:12:00Z)
//
// A version that starts with a digit (release builds) gets a "v" prefix;
// "dev" and "main" are shown as they are.
func VersionString() string {
	version := Version
	if version != "" && version[0] >= '0' && version[0] <= '9' {
		version = "v" + version
	}
	commit := Commit
	if len(commit) > shortCommitLen {
		commit = commit[:shortCommitLen]
	}
	return fmt.Sprintf("openLitfass %s (commit %s, committed %s, built %s)",
		version, commit, CommitTime, BuildTime)
}
