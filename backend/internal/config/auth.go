package config

import (
	"fmt"
	"net/url"
	"regexp"
)

// AuthEnvPrefix starts every SourceConfig.AuthEnv. Source files are
// public and may come from contributors: the prefix keeps them from
// pointing a source at any other variable of the environment (a CI token,
// say) and sending it to their host.
const AuthEnvPrefix = "OL_AUTH_"

var authEnvName = regexp.MustCompile(`^OL_AUTH_[A-Z0-9_]+$`)

// ValidateAuthEnv checks SourceConfig.AuthEnv against the source's url:
// an empty name is fine, otherwise the name must be AuthEnvPrefix followed
// by upper-case letters, digits and underscores, and the url must be an
// https URL with a host - credentials are never sent in clear text.
func ValidateAuthEnv(name, rawURL string) error {
	if name == "" {
		return nil
	}
	if !authEnvName.MatchString(name) {
		return fmt.Errorf("authEnv %q: must start with %s followed by A-Z, 0-9 or _", name, AuthEnvPrefix)
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return fmt.Errorf("authEnv %q: credentials are only sent over https, the source's url must start with https://", name)
	}
	return nil
}
