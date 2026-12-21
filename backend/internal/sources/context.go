package sources

import (
	"context"

	"openlitfass/backend/internal/model"
)

type ignoreRobotsKey struct{}

// withRobotsIgnored marks ctx so requests made with it skip the robots.txt
// check (source config "ignoreRobots").
func withRobotsIgnored(ctx context.Context) context.Context {
	return context.WithValue(ctx, ignoreRobotsKey{}, true)
}

func robotsIgnored(ctx context.Context) bool {
	v, _ := ctx.Value(ignoreRobotsKey{}).(bool)
	return v
}

// withIgnoreRobots runs inner with the robots.txt check switched off.
func withIgnoreRobots(inner Source) Source {
	return &contextSource{inner: inner, key: ignoreRobotsKey{}}
}

type ignoreTdmKey struct{}

type ignoreNoindexKey struct{}

type htmlPageKey struct{}

// asHTMLPage marks requests for an HTML page a source scrapes, the only
// ones generic noindex/noarchive directives apply to.
func asHTMLPage(ctx context.Context) context.Context {
	return context.WithValue(ctx, htmlPageKey{}, true)
}

func isHTMLPage(ctx context.Context) bool {
	v, _ := ctx.Value(htmlPageKey{}).(bool)
	return v
}

func tdmIgnored(ctx context.Context) bool {
	v, _ := ctx.Value(ignoreTdmKey{}).(bool)
	return v
}

func noindexIgnored(ctx context.Context) bool {
	v, _ := ctx.Value(ignoreNoindexKey{}).(bool)
	return v
}

// withIgnoreTdm runs inner without the TDM reservation check (source config
// "ignoreTdm").
func withIgnoreTdm(inner Source) Source {
	return &contextSource{inner: inner, key: ignoreTdmKey{}}
}

// withIgnoreNoindex runs inner without the noindex/noarchive check (source
// config "ignoreNoindex").
func withIgnoreNoindex(inner Source) Source {
	return &contextSource{inner: inner, key: ignoreNoindexKey{}}
}

// contextSource runs inner with key set to true in its context.
type contextSource struct {
	inner Source
	key   any
}

func (s *contextSource) Name() string { return s.inner.Name() }

func (s *contextSource) Fetch(ctx context.Context) ([]model.Event, error) {
	return s.inner.Fetch(context.WithValue(ctx, s.key, true))
}

type credentialsKey struct{}

// withCredentials marks ctx so that requests made with it carry c where
// c.sendsTo allows.
func withCredentials(ctx context.Context, c *credentials) context.Context {
	return context.WithValue(ctx, credentialsKey{}, c)
}

// credentialsFrom returns the credentials of the source ctx belongs to,
// or nil.
func credentialsFrom(ctx context.Context) *credentials {
	c, _ := ctx.Value(credentialsKey{}).(*credentials)
	return c
}
