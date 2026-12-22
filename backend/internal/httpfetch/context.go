package httpfetch

import "context"

// The options of one source travel in the context of its requests: the
// decorators of package sources set them, the transport reads them.

type ignoreRobotsKey struct{}

// WithRobotsIgnored marks ctx so requests made with it skip the robots.txt
// check (source config "ignoreRobots").
func WithRobotsIgnored(ctx context.Context) context.Context {
	return context.WithValue(ctx, ignoreRobotsKey{}, true)
}

func robotsIgnored(ctx context.Context) bool {
	v, _ := ctx.Value(ignoreRobotsKey{}).(bool)
	return v
}

type ignoreTdmKey struct{}

// WithTDMIgnored marks ctx so requests made with it skip the TDM
// reservation check (source config "ignoreTdm").
func WithTDMIgnored(ctx context.Context) context.Context {
	return context.WithValue(ctx, ignoreTdmKey{}, true)
}

func tdmIgnored(ctx context.Context) bool {
	v, _ := ctx.Value(ignoreTdmKey{}).(bool)
	return v
}

type ignoreNoindexKey struct{}

// WithNoindexIgnored marks ctx so requests made with it skip the
// noindex/noarchive check (source config "ignoreNoindex").
func WithNoindexIgnored(ctx context.Context) context.Context {
	return context.WithValue(ctx, ignoreNoindexKey{}, true)
}

func noindexIgnored(ctx context.Context) bool {
	v, _ := ctx.Value(ignoreNoindexKey{}).(bool)
	return v
}

type htmlPageKey struct{}

// AsHTMLPage marks requests for an HTML page a source scrapes, the only
// ones generic noindex/noarchive directives apply to.
func AsHTMLPage(ctx context.Context) context.Context {
	return context.WithValue(ctx, htmlPageKey{}, true)
}

func isHTMLPage(ctx context.Context) bool {
	v, _ := ctx.Value(htmlPageKey{}).(bool)
	return v
}

// robotsAgentsFor returns the X-Robots-Tag directives that apply to the
// request: unprefixed ones only on an HTML page.
func robotsAgentsFor(ctx context.Context) robotsAgents {
	if isHTMLPage(ctx) {
		return ownTokenOrUnprefixed
	}
	return ownToken
}

type credentialsKey struct{}

// WithCredentials marks ctx so that requests made with it carry c where
// c allows (see Credentials).
func WithCredentials(ctx context.Context, c *Credentials) context.Context {
	return context.WithValue(ctx, credentialsKey{}, c)
}

// CredentialsFrom returns the credentials of the source ctx belongs to,
// or nil.
func CredentialsFrom(ctx context.Context) *Credentials {
	c, _ := ctx.Value(credentialsKey{}).(*Credentials)
	return c
}
