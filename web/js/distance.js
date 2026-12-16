/* openLitfass – Entfernungen für den Filter "In der Nähe"
   Reine Funktionen ohne DOM, damit sie auch außerhalb des Browsers
   getestet werden können. Der Standort bleibt im Browser: hier wird nur
   gerechnet, nichts gespeichert oder gesendet. */
((root, factory) => {
  const api = factory();
  if (typeof module === "object" && module.exports) module.exports = api;
  else root.openLitfassDistance = api;
})(typeof self !== "undefined" ? self : globalThis, () => {
  "use strict";

  // Mittlerer Erdradius (IUGG); für Entfernungen im Ort genügt die Kugel.
  const EARTH_RADIUS_KM = 6371.0088;
  const RADII_KM = [1, 3, 10];

  function toRad(deg) { return (deg * Math.PI) / 180; }

  // 0/0 gilt wie in der Kartenansicht als "keine Koordinaten": so liefern
  // manche Quellen leere Felder.
  function validCoords(lat, lng) {
    if (lat === null || lat === undefined || lat === "" || lng === null || lng === undefined || lng === "") return null;
    const a = Number(lat), b = Number(lng);
    if (!Number.isFinite(a) || !Number.isFinite(b)) return null;
    if (a < -90 || a > 90 || b < -180 || b > 180) return null;
    if (a === 0 && b === 0) return null;
    return { lat: a, lng: b };
  }

  // Haversine-Formel: Großkreisentfernung zwischen zwei Punkten in km.
  function distanceKm(from, to) {
    const dLat = toRad(to.lat - from.lat);
    const dLng = toRad(to.lng - from.lng);
    const h = Math.sin(dLat / 2) ** 2 +
      Math.cos(toRad(from.lat)) * Math.cos(toRad(to.lat)) * Math.sin(dLng / 2) ** 2;
    return 2 * EARTH_RADIUS_KM * Math.asin(Math.min(1, Math.sqrt(h)));
  }

  // Koordinaten eines Termins: aus der Quelle (location.lat/lng), sonst
  // die des erkannten Orts aus places.json (lat/lon).
  function eventCoords(ev, placeById) {
    const loc = ev && ev.location;
    const own = loc ? validCoords(loc.lat, loc.lng) : null;
    if (own) return own;
    const place = ev && ev.placeId && placeById ? placeById.get(ev.placeId) : null;
    return place ? validCoords(place.lat, place.lon) : null;
  }

  // Behält die Termine im Umkreis. Termine ohne Koordinaten fallen heraus
  // und werden gezählt, damit die Liste sagen kann, wie viele fehlen.
  function filterByRadius(events, origin, radiusKm, coordsOf) {
    const kept = [];
    let noCoords = 0;
    for (const ev of events) {
      const c = coordsOf(ev);
      if (!c) { noCoords++; continue; }
      if (distanceKm(origin, c) <= radiusKm) kept.push(ev);
    }
    return { kept, noCoords };
  }

  // Sortiert nach Entfernung, innerhalb derselben Gruppe (z. B. Tag):
  // die Reihenfolge der Gruppen bleibt, Termine ohne Entfernung kommen ans
  // Ende ihrer Gruppe, Gleichstände behalten ihre bisherige Reihenfolge.
  function sortByDistance(events, distanceOf, groupOf) {
    const groupRank = new Map();
    const keyed = events.map((ev, i) => {
      const g = groupOf ? groupOf(ev) : "";
      if (!groupRank.has(g)) groupRank.set(g, groupRank.size);
      const d = distanceOf(ev);
      return { ev, i, g: groupRank.get(g), d: d === null || d === undefined ? Infinity : d };
    });
    keyed.sort((a, b) => a.g - b.g || a.d - b.d || a.i - b.i);
    return keyed.map((k) => k.ev);
  }

  // "350 m", "2,4 km", "12 km": grob genug, dass niemand aus der Anzeige
  // auf den genauen Standort schließen muss, fein genug für den Weg.
  function formatDistance(km) {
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

  return { RADII_KM, validCoords, distanceKm, eventCoords, filterByRadius, sortByDistance, formatDistance };
});
