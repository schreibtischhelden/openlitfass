/* openLitfass – distances for the filter "In der Nähe"
   Pure functions without DOM, so they can be tested outside the browser. The
   position stays in the browser: this only calculates, nothing is stored or
   sent. */

/** @typedef {{ lat: number, lng: number }} Coords */

// Mean earth radius (IUGG); a sphere is precise enough within a town.
const EARTH_RADIUS_KM = 6371.0088;

/** Radii the filter offers, in km. */
export const RADII_KM = [1, 3, 10];

function toRad(deg) { return (deg * Math.PI) / 180; }

function isBlank(v) { return v === null || v === undefined || v === ""; }

/**
 * Checks a pair of coordinates. 0/0 means "no coordinates", as in the map
 * snippet: some sources fill empty fields that way.
 *
 * @param {unknown} lat
 * @param {unknown} lng
 * @returns {Coords | null} null when they are missing or out of range.
 */
export function validCoords(lat, lng) {
  if (isBlank(lat) || isBlank(lng)) return null;
  const a = Number(lat);
  const b = Number(lng);
  if (!Number.isFinite(a) || !Number.isFinite(b)) return null;
  if (a < -90 || a > 90 || b < -180 || b > 180) return null;
  if (a === 0 && b === 0) return null;
  return { lat: a, lng: b };
}

/**
 * Great-circle distance between two points (haversine formula).
 *
 * @param {Coords} from
 * @param {Coords} to
 * @returns {number} Distance in km.
 */
export function distanceKm(from, to) {
  const dLat = toRad(to.lat - from.lat);
  const dLng = toRad(to.lng - from.lng);
  const h = Math.sin(dLat / 2) ** 2 +
    Math.cos(toRad(from.lat)) * Math.cos(toRad(to.lat)) * Math.sin(dLng / 2) ** 2;
  return 2 * EARTH_RADIUS_KM * Math.asin(Math.min(1, Math.sqrt(h)));
}

/**
 * Coordinates of an event: from the source (location.lat/lng), otherwise
 * those of the recognised place in places.json (lat/lon).
 *
 * @param {object} ev
 * @param {Map<string, object>} [placeById]
 * @returns {Coords | null}
 */
export function eventCoords(ev, placeById) {
  const loc = ev?.location;
  const own = loc ? validCoords(loc.lat, loc.lng) : null;
  if (own) return own;
  const place = ev?.placeId && placeById ? placeById.get(ev.placeId) : null;
  return place ? validCoords(place.lat, place.lon) : null;
}

/**
 * Keeps the events within a radius. Events without coordinates drop out and
 * are counted, so the list can say how many are missing.
 *
 * @param {object[]} events
 * @param {Coords} origin
 * @param {number} radiusKm
 * @param {(ev: object) => Coords | null} coordsOf
 * @returns {{ kept: object[], noCoords: number }}
 */
export function filterByRadius(events, origin, radiusKm, coordsOf) {
  const kept = [];
  let noCoords = 0;
  for (const ev of events) {
    const c = coordsOf(ev);
    if (!c) { noCoords++; continue; }
    if (distanceKm(origin, c) <= radiusKm) kept.push(ev);
  }
  return { kept, noCoords };
}

/**
 * Sorts by distance within each group (such as a day): the groups keep their
 * order, events without a distance go to the end of their group, ties keep
 * their previous order.
 *
 * @param {object[]} events
 * @param {(ev: object) => number | null | undefined} distanceOf
 * @param {(ev: object) => string} [groupOf]
 * @returns {object[]} A new array.
 */
export function sortByDistance(events, distanceOf, groupOf) {
  const groupRank = new Map();
  const keyed = events.map((ev, i) => {
    const g = groupOf ? groupOf(ev) : "";
    if (!groupRank.has(g)) groupRank.set(g, groupRank.size);
    return { ev, i, g: groupRank.get(g), d: distanceOf(ev) ?? Infinity };
  });
  keyed.sort((a, b) => a.g - b.g || a.d - b.d || a.i - b.i);
  return keyed.map((k) => k.ev);
}

/**
 * "350 m", "2,4 km", "12 km": coarse enough that nobody can tell the exact
 * position from it, fine enough for the way.
 *
 * @param {number} km
 * @returns {string} "" for an invalid distance.
 */
export function formatDistance(km) {
  if (!Number.isFinite(km) || km < 0) return "";
  if (km < 0.1) return "< 100 m";
  const m = Math.round((km * 1000) / 50) * 50;
  if (m < 1000) return `${m} m`;
  if (km < 10) {
    const r = Math.round(km * 10) / 10;
    return r >= 10 ? "10 km" : `${r.toFixed(1).replace(".", ",")} km`;
  }
  return `${Math.round(km)} km`;
}
