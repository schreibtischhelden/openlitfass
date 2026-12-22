package settings

import (
	"fmt"
	"os"
)

// DefaultHealthAddr is where serve opens the health listener when
// OL_HEALTH_ADDR is not set at all. It is loopback only, so the container's
// HEALTHCHECK can reach it and nobody else can.
const DefaultHealthAddr = "127.0.0.1:8081"

// ResolveWebDir returns the core frontend directory: the -web flag, else
// $OL_WEB_DIR, else the built-in path of the container image, which only
// counts if it exists. The first one that is set must be a directory;
// otherwise the error names the flag and the variable.
func ResolveWebDir(flagValue string) (string, error) {
	return resolveWebDir(flagValue, defaultWebDir)
}

func resolveWebDir(flagValue, builtin string) (string, error) {
	switch {
	case flagValue != "":
		return checkWebDir(flagValue, "-web")
	case os.Getenv(EnvWebDir) != "":
		return checkWebDir(os.Getenv(EnvWebDir), EnvWebDir)
	}
	if isDir(builtin) {
		return builtin, nil
	}
	return "", fmt.Errorf("no core frontend directory: set -web or %s (the built-in %s does not exist)", EnvWebDir, builtin)
}

func checkWebDir(dir, source string) (string, error) {
	if !isDir(dir) {
		return "", fmt.Errorf("%s %q is not a directory", source, dir)
	}
	return dir, nil
}

// isDir reports whether path is an existing directory; the paths come from
// the operator's own flag and environment.
func isDir(path string) bool {
	info, err := os.Stat(path) //nolint:gosec // G703: operator-supplied path, only checked for being a directory
	return err == nil && info.IsDir()
}

// ResolveHealthAddr returns the listen address of the health listener: the
// -health-addr flag if given (flagSet), else $OL_HEALTH_ADDR if it is set,
// else DefaultHealthAddr. An empty value switches the listener off.
func ResolveHealthAddr(flagValue string, flagSet bool) string {
	if flagSet {
		return flagValue
	}
	if v, ok := os.LookupEnv(EnvHealthAddr); ok {
		return v
	}
	return DefaultHealthAddr
}
