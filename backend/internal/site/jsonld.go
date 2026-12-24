package site

import (
	"time"

	"openlitfass/backend/internal/i18n"
	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/openinghours"
)

// eventJSONLD is the schema.org Event shown to search engines; loc is the
// instance timezone.
func eventJSONLD(e staticEvent, canonical string, loc *time.Location, texts *i18n.Catalogue) map[string]any {
	status := "https://schema.org/EventScheduled"
	switch {
	case e.Postponed:
		status = "https://schema.org/EventPostponed"
	case e.Cancelled:
		status = "https://schema.org/EventCancelled"
	}
	ld := map[string]any{
		"@context":            "https://schema.org",
		"@type":               "Event",
		"name":                e.Title,
		"startDate":           isoDateTime(e.Date, e.StartTime, loc),
		"eventStatus":         status,
		"eventAttendanceMode": "https://schema.org/OfflineEventAttendanceMode",
	}
	switch {
	case model.EndsNextDay(e.StartTime, e.EndTime):
		ld["endDate"] = isoDateTime(model.NextDay(e.Date), e.EndTime, loc)
	case e.EndTime != "" && e.EndTime > e.StartTime:
		ld["endDate"] = isoDateTime(e.Date, e.EndTime, loc)
	}
	if e.Description != "" {
		ld["description"] = e.Description
	}
	if canonical != "" {
		ld["url"] = canonical
	}
	if e.Location.Name != "" || e.Location.Address != "" {
		place := map[string]any{"@type": "Place", "name": firstNonEmpty(e.Location.Name, e.Location.Address)}
		if e.Location.Address != "" {
			place["address"] = e.Location.Address
		}
		if e.Location.Lat != nil && e.Location.Lng != nil {
			place["geo"] = map[string]any{"@type": "GeoCoordinates", "latitude": *e.Location.Lat, "longitude": *e.Location.Lng}
		}
		ld["location"] = place
	}
	if e.Organizer != "" {
		ld["organizer"] = map[string]any{"@type": "Organization", "name": e.Organizer}
	}
	if e.Image != "" {
		ld["image"] = e.Image
	}
	if e.Price.Free {
		ld["isAccessibleForFree"] = true
	}
	if offer := offersJSONLD(e, texts); offer != nil {
		ld["offers"] = offer
	}
	return ld
}

// offersJSONLD is the schema.org Offer of an event: one per known price,
// with a name for the labelled ones (advance sale and door); a sold-out
// event gets an Offer even without a price, since availability is what it
// has to say. One Offer stays a plain object, as before advance and door
// prices; two become a list. nil when there is nothing to offer.
func offersJSONLD(e staticEvent, texts *i18n.Catalogue) any {
	type priced struct {
		name   string
		amount float64
	}
	var prices []priced
	switch p := e.Price; {
	case p.Free:
	case p.Labelled():
		if p.Advance != nil {
			prices = append(prices, priced{texts.T("backend.offer.advance"), *p.Advance})
		}
		if p.Door != nil {
			prices = append(prices, priced{texts.T("backend.offer.door"), *p.Door})
		}
	case p.Amount != nil:
		prices = append(prices, priced{"", *p.Amount})
	}
	if len(prices) == 0 && !e.SoldOut {
		return nil
	}
	offer := func() map[string]any {
		o := map[string]any{"@type": "Offer"}
		if e.SoldOut {
			o["availability"] = "https://schema.org/SoldOut"
		}
		if e.URL != "" {
			o["url"] = e.URL
		}
		return o
	}
	if len(prices) == 0 {
		return offer()
	}
	offers := make([]map[string]any, 0, len(prices))
	for _, p := range prices {
		o := offer()
		if p.name != "" {
			o["name"] = p.name
		}
		o["price"] = p.amount
		o["priceCurrency"] = "EUR"
		offers = append(offers, o)
	}
	if len(offers) == 1 {
		return offers[0]
	}
	return offers
}

// placeJSONLD is the schema.org Place shown to search engines.
func placeJSONLD(p staticPlace, canonical string) map[string]any {
	ld := map[string]any{
		"@context": "https://schema.org",
		"@type":    "Place",
		"name":     p.Name,
	}
	if p.Description != "" {
		ld["description"] = p.Description
	}
	if p.Address != "" {
		ld["address"] = p.Address
	}
	if p.Lat != 0 || p.Lon != 0 {
		ld["geo"] = map[string]any{"@type": "GeoCoordinates", "latitude": p.Lat, "longitude": p.Lon}
	}
	if p.URL != "" {
		ld["sameAs"] = p.URL
	}
	if oh := openinghours.Schema(p.HoursRules); len(oh) > 0 {
		ld["openingHours"] = oh
	}
	if canonical != "" {
		ld["url"] = canonical
	}
	return ld
}
