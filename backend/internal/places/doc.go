// Package places loads an instance's curated places (<instance>/places.json):
// sights, parks, venues, markets - things without a date that the frontend
// shows in its own "Orte" view, each with the upcoming events held there.
//
// Format:
//
//	{
//	  "types": [ { "name": "Sehenswürdigkeit", "icon": ["M…"] }, … ],
//	  "places": [ {
//	    "id": "juedischer-friedhof",          // stable, used in links: #ort/<id>
//	    "name": "Jüdischer Friedhof Weißensee",
//	    "type": "Sehenswürdigkeit",            // one of types[].name
//	    "description": "…", "address": "…",
//	    "lat": 52.546, "lon": 13.456,         // optional, for the map link and snippet
//	    "url": "https://…",                    // optional, own website
//	    "openingHours": "…", "season": "…",    // optional, free text
//	    "hours": "Mo-Fr 10:00-18:00; PH off",  // optional, see openinghours.Parse
//	    "match": ["Jüdischer Friedhof"],       // optional, see Matches
//	    "refs": ["osm:way/123", "vow:5809"],   // optional, see Lookup
//	    "origin": {                            // optional, see Origin
//	      "hours": { "name": "OpenStreetMap", "url": "https://…", "checked": "2026-11-22", "unconfirmed": true }
//	    }
//	  } ],
//	  "publicHolidays": "feiertage"           // optional, a list in holidays.json, for PH in hours
//	}
package places
