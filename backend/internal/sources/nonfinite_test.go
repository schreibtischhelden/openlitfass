package sources

import (
	"testing"
	"time"

	"openlitfass/backend/internal/config"
	"openlitfass/backend/internal/model"
)

func TestParseGeoNonFinite(t *testing.T) {
	for _, in := range []string{"NaN;13.4", "52.5;Inf", "-Infinity;13.4", "1e999;13.4"} {
		t.Run(in, func(t *testing.T) {
			// Act
			lat, lng, ok := parseGeo(in)

			// Assert
			if ok {
				t.Errorf("coordinates = %v, %v, want none", lat, lng)
			}
		})
	}
}

// Another instance's events.json and inbox files carry numbers as JSON
// numbers only, so a non-finite one fails that source or file, not the run.
func TestDecodedNumbersRejectNonFinite(t *testing.T) {
	for _, value := range []string{"1e999", "-1e999", "NaN", `"NaN"`} {
		t.Run(value, func(t *testing.T) {
			// Arrange
			event := []byte(`{"title":"x","date":"2030-06-20","price":{"amount":` + value + `}}`)

			// Act
			_, remoteErr := parseInstanceEvents([]byte(`{"events":[`+string(event)+`]}`), config.Source{}, remoteSite{}, Run{Clock: model.FixedClock(time.UTC, testNow)})
			_, inboxErr := parseInboxTemplate(event, "x.json", time.Time{})

			// Assert
			if remoteErr == nil || inboxErr == nil {
				t.Errorf("errors = %v, %v, want both", remoteErr, inboxErr)
			}
		})
	}
}
