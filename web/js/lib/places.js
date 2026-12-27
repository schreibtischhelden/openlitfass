/* openLitfass – search and order of the places
   Pure functions without DOM, so they can be tested outside the browser. */
import { isOpenDuring } from "./hours.js";
import { fold } from "./search.js";

/**
 * Places in whose name, type or address every word of the query occurs.
 *
 * @param {Place[]} places
 * @param {string} query
 * @returns {Place[]} All places for an empty query.
 */
export function findPlaces(places, query) {
  const words = fold(query).split(/\s+/).filter(Boolean);
  if (!words.length) return places;
  return places.filter(({ name, type, address }) => {
    const text = fold([name, type, address].filter(Boolean).join(" "));
    return words.every((word) => text.includes(word));
  });
}

/**
 * @param {Place[]} places
 * @param {Iterable<import("./filter.js").Attribute>} features
 * @returns {Place[]} The places that have all of them.
 */
export function withFeatures(places, features) {
  const wanted = [...features];
  return wanted.length ? places.filter((place) => wanted.every((feature) => place.features?.includes(feature))) : places;
}

/**
 * Splits places by their opening hours on some days.
 *
 * @param {Place[]} places
 * @param {{ from: string, to: string }} range
 * @param {Set<string>} holidays
 * @returns {{ open: Place[], unknown: Place[] }} unknown: without hours that
 *   can be judged.
 */
export function openPlaces(places, range, holidays) {
  return {
    open: places.filter(({ hoursRules }) => hoursRules?.length && isOpenDuring(hoursRules, range, holidays)),
    unknown: places.filter(({ hoursRules }) => !hoursRules?.length)
  };
}

/**
 * Sorts by distance where it is known; the others follow, places with
 * upcoming events first, then by name.
 *
 * @param {Place[]} places
 * @param {{ hasEvents: (place: Place) => boolean, distanceOf: (place: Place) => number | null, locale: string }} by
 * @returns {Place[]} A new array.
 */
export function sortPlaces(places, { hasEvents, distanceOf, locale }) {
  const { compare } = new Intl.Collator(locale, { numeric: true });
  const keyed = places.map((place) => ({
    place, distance: distanceOf(place) ?? Number.MAX_VALUE, rank: hasEvents(place) ? 0 : 1
  }));
  keyed.sort((a, b) => a.distance - b.distance || a.rank - b.rank || compare(a.place.name, b.place.name));
  return keyed.map(({ place }) => place);
}
