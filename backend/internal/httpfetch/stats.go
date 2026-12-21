package httpfetch

import (
	"context"
	"sync/atomic"
)

// FetchStats counts what the HTTP cache did for the requests made with a
// context from WithFetchStats.
type FetchStats struct {
	cacheHits atomic.Int64
}

// CacheHits is the number of responses served from the HTTP cache after
// the server answered 304 Not Modified.
func (s *FetchStats) CacheHits() int { return int(s.cacheHits.Load()) }

type fetchStatsKey struct{}

// WithFetchStats returns a context whose requests are counted in the
// returned FetchStats.
func WithFetchStats(ctx context.Context) (context.Context, *FetchStats) {
	s := &FetchStats{}
	return context.WithValue(ctx, fetchStatsKey{}, s), s
}

func countCacheHit(ctx context.Context) {
	if s, ok := ctx.Value(fetchStatsKey{}).(*FetchStats); ok {
		s.cacheHits.Add(1)
	}
}
