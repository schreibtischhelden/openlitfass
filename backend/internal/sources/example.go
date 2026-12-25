package sources

import (
	"context"
	"time"

	"openlitfass/backend/internal/model"
)

// exampleSource is a template that demonstrates the Source interface. It is
// NOT registered in All() (see source.go) so it has no effect on real runs.
// Copy this file when wiring up a real source: implement Name() and Fetch(),
// normalize into model.Event, set Source.Name/Source.SourceID (used to
// derive a stable Event.ID and to dedupe), and use Clock.LocalParts to turn
// a time.Time into the Date/StartTime/EndTime strings the frontend expects.
type exampleSource struct {
	clock model.Clock
}

func newExampleSource(clk model.Clock) *exampleSource {
	return &exampleSource{clock: clk}
}

func (s *exampleSource) Name() string {
	return "example-placeholder"
}

func (s *exampleSource) Fetch(_ context.Context) ([]model.Event, error) {
	now := s.clock.Now().UTC()
	start := now.Add(48 * time.Hour).Truncate(time.Hour)
	end := start.Add(2 * time.Hour)

	date, startTime := s.clock.LocalParts(start)
	_, endTime := s.clock.LocalParts(end)

	events := []model.Event{
		{
			Title:       "Beispiel-Event (Platzhalter-Quelle)",
			Description: "Demonstriert das Source-Interface. Durch eine echte Quelle ersetzen.",
			Category:    "Unkategorisiert",
			Date:        date,
			StartTime:   startTime,
			EndTime:     endTime,
			Location: model.Location{
				Name: "Marktplatz",
			},
			Price:     model.Price{Free: true, Amount: nil},
			Organizer: "",
			Source: model.SourceRef{
				Name:     s.Name(),
				SourceID: "example-1",
			},
			LastSeen: now,
		},
	}
	return events, nil
}
