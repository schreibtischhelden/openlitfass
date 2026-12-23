package ics

import (
	"fmt"
	"testing"

	"openlitfass/backend/internal/model"
)

// BenchmarkRenderSingleEvents renders one calendar per event, as
// build-site does for the "In Kalender" downloads.
func BenchmarkRenderSingleEvents(b *testing.B) {
	events := make([]model.Event, 100)
	for i := range events {
		events[i] = model.Event{
			ID: fmt.Sprintf("event-%d", i), Title: "Lesung",
			Date: fmt.Sprintf("2027-%02d-10", 1+i%12), StartTime: "19:00",
		}
	}
	base := cal(false)
	b.ReportAllocs()
	for b.Loop() {
		base.Zones = &ZoneCache{} // one per build
		for _, e := range events {
			c := base
			c.Events = []model.Event{e}
			Render(c)
		}
	}
}
