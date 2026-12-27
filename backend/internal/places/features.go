package places

import (
	"fmt"
	"slices"

	"openlitfass/backend/internal/model"
)

// The features of a place: the words of the attributes of events, the same in
// every language.
const (
	FeatureFree         = "free"
	FeatureFamily       = "family"
	FeatureTicket       = "ticket"
	FeatureRegistration = "registration"
)

var features = []string{FeatureFree, FeatureFamily, FeatureTicket, FeatureRegistration}

func checkFeatures(list []string) error {
	for _, f := range list {
		if !slices.Contains(features, f) {
			return fmt.Errorf("features: unknown %q, want one of %q", f, features)
		}
	}
	return nil
}

// Inherit gives every event the features of its place (PlaceID, see Assign).
//
// The order of precedence is event, then source and category rules, then
// place. The first two have been applied by fetch, so a place only adds what
// is still missing and never takes anything away. An attribute that is off says
// nothing, but a known price does: an event with a price does not become free.
func (f *File) Inherit(events []model.Event) {
	for i := range events {
		e := &events[i]
		if e.PlaceID == "" {
			continue
		}
		p, ok := f.Lookup(e.PlaceID)
		if !ok {
			continue
		}
		for _, feature := range p.Features {
			switch feature {
			case FeatureFree:
				if !e.Price.Known() {
					e.Price = model.Price{Free: true}
				}
			case FeatureFamily:
				e.FamilyFriendly = true
			case FeatureTicket:
				e.TicketRequired = true
			case FeatureRegistration:
				e.RegistrationRequired = true
			}
		}
	}
}
