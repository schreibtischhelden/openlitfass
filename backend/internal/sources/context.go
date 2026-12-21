package sources

import (
	"context"

	"openlitfass/backend/internal/httpfetch"
	"openlitfass/backend/internal/model"
)

// withIgnoreRobots runs inner with the robots.txt check switched off
// (source config "ignoreRobots").
func withIgnoreRobots(inner Source) Source {
	return &contextSource{inner: inner, with: httpfetch.WithRobotsIgnored}
}

// withIgnoreTdm runs inner without the TDM reservation check (source config
// "ignoreTdm").
func withIgnoreTdm(inner Source) Source {
	return &contextSource{inner: inner, with: httpfetch.WithTDMIgnored}
}

// withIgnoreNoindex runs inner without the noindex/noarchive check (source
// config "ignoreNoindex").
func withIgnoreNoindex(inner Source) Source {
	return &contextSource{inner: inner, with: httpfetch.WithNoindexIgnored}
}

// contextSource runs inner with a transport option (package httpfetch) set
// in its context.
type contextSource struct {
	inner Source
	with  func(context.Context) context.Context
}

func (s *contextSource) Name() string { return s.inner.Name() }

func (s *contextSource) Fetch(ctx context.Context) ([]model.Event, error) {
	return s.inner.Fetch(s.with(ctx))
}
