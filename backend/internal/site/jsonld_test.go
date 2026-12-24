package site

import (
	"encoding/json"
	"testing"
	"time"

	"openlitfass/backend/internal/model"
)

func TestEventJSONLDStatusAndAvailability(t *testing.T) {
	price := 12.5
	tests := []struct {
		name         string
		ev           model.Event
		status       string
		availability string // "" = no offers
	}{
		{"scheduled without price", model.Event{Title: "a", Date: "2026-12-20"}, "EventScheduled", ""},
		{"sold out with price", model.Event{Title: "b", Date: "2026-12-20", SoldOut: true, Price: model.Price{Amount: &price}}, "EventScheduled", "https://schema.org/SoldOut"},
		{"sold out without price", model.Event{Title: "c", Date: "2026-12-20", SoldOut: true}, "EventScheduled", "https://schema.org/SoldOut"},
		{"cancelled", model.Event{Title: "d", Date: "2026-12-20", Cancelled: true}, "EventCancelled", ""},
		{"postponed", model.Event{Title: "e", Date: "2026-12-20", Cancelled: true, Postponed: true}, "EventPostponed", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			ld := eventJSONLD(staticEvent{Event: tt.ev}, "", testLoc, german)

			// Assert
			if ld["eventStatus"] != "https://schema.org/"+tt.status {
				t.Errorf("eventStatus = %v, want %s", ld["eventStatus"], tt.status)
			}
			offer, _ := ld["offers"].(map[string]any)
			if tt.availability == "" {
				if offer != nil && offer["availability"] != nil {
					t.Errorf("unexpected availability: %v", offer)
				}
				return
			}
			if offer == nil || offer["availability"] != tt.availability {
				t.Errorf("offers = %v, want availability %s", offer, tt.availability)
			}
		})
	}
}

func TestPriceTextAndOffers(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	tests := []struct {
		name      string
		price     model.Price
		soldOut   bool
		wantText  string
		wantOffer string // JSON of ld["offers"], "" = none
	}{
		{"unknown", model.Price{}, false, "", ""},
		{"free", model.Price{Free: true}, false, "kostenlos", ""},
		{"amount", model.Price{Amount: f(12)}, false, "12 €", `{"@type":"Offer","price":12,"priceCurrency":"EUR","url":"https://x.example/e"}`},
		{"advance", model.Price{Advance: f(11.34)}, false, "VVK 11,34 €", `{"@type":"Offer","name":"Vorverkauf","price":11.34,"priceCurrency":"EUR","url":"https://x.example/e"}`},
		{"door", model.Price{Door: f(15)}, false, "AK 15 €", `{"@type":"Offer","name":"Abendkasse","price":15,"priceCurrency":"EUR","url":"https://x.example/e"}`},
		{
			"advance and door, sold out", model.Price{Advance: f(11.34), Door: f(15)}, true, "VVK 11,34 € · AK 15 €",
			`[{"@type":"Offer","availability":"https://schema.org/SoldOut","name":"Vorverkauf","price":11.34,"priceCurrency":"EUR","url":"https://x.example/e"},` +
				`{"@type":"Offer","availability":"https://schema.org/SoldOut","name":"Abendkasse","price":15,"priceCurrency":"EUR","url":"https://x.example/e"}]`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			ev := model.Event{Title: "a", Date: "2026-12-20", URL: "https://x.example/e", Price: tt.price, SoldOut: tt.soldOut}

			// Act
			se := newStaticEvent(ev, german)
			ld := eventJSONLD(se, "", testLoc, german)

			// Assert
			if se.PriceText != tt.wantText {
				t.Errorf("PriceText = %q, want %q", se.PriceText, tt.wantText)
			}
			got := ""
			if o, ok := ld["offers"]; ok {
				b, err := json.Marshal(o)
				if err != nil {
					t.Fatal(err)
				}
				got = string(b)
			}
			if got != tt.wantOffer {
				t.Errorf("offers = %s, want %s", got, tt.wantOffer)
			}
			if free := ld["isAccessibleForFree"] == true; free != tt.price.Free {
				t.Errorf("isAccessibleForFree = %v, want %v", free, tt.price.Free)
			}
		})
	}
}

func TestEventJSONLDEndDate(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, date, start, end string
		want                   any // nil = no endDate
	}{
		{"same day", "2026-12-20", "19:00", "21:00", "2026-12-20T21:00:00+01:00"},
		{"past midnight at the end of the year", "2026-12-31", "22:00", "02:00", "2027-01-01T02:00:00+01:00"},
		{"spring clock change", "2027-03-27", "22:00", "04:00", "2027-03-28T04:00:00+02:00"},
		{"autumn clock change", "2027-10-30", "22:00", "04:00", "2027-10-31T04:00:00+01:00"},
		{"end equals start", "2026-12-20", "22:00", "22:00", nil},
		{"no end", "2026-12-20", "22:00", "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ev := model.Event{Title: "a", Date: tt.date, StartTime: tt.start, EndTime: tt.end}

			ld := eventJSONLD(staticEvent{Event: ev}, "", berlin, german)

			if ld["endDate"] != tt.want {
				t.Errorf("endDate = %v, want %v", ld["endDate"], tt.want)
			}
		})
	}
}
