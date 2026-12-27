/* openLitfass – which events the list shows
   Pure functions without DOM. */
import { filterByRadius, sortByDistance } from "./distance.js";
import { matcher } from "./search.js";

/** @typedef {"free" | "family" | "ticket" | "registration"} Attribute */

/**
 * Tests behind the attribute filters, in the order of the panel.
 *
 * @type {Record<Attribute, (ev: CalendarEvent) => boolean>}
 */
export const ATTRIBUTES = {
  free: (ev) => Boolean(ev.price?.free),
  family: (ev) => Boolean(ev.familyFriendly),
  ticket: (ev) => Boolean(ev.ticketRequired),
  registration: (ev) => Boolean(ev.registrationRequired)
};

const LAST_DAY = "9999-12-31";

/**
 * Upcoming events that match the filters. The search looks through all days,
 * not only the period.
 *
 * @param {CalendarEvent[]} events Sorted by date and time.
 * @param {object} filters
 * @param {string} filters.today
 * @param {{ from: string, to: string } | null} [filters.range] null: all days.
 * @param {string} [filters.search]
 * @param {import("./search.js").SearchField} [filters.searchField] See matcher.
 * @param {Set<string>} [filters.categories] An event also matches by the group
 *   of its category.
 * @param {Map<string, string>} [filters.categoryGroup] Category to group.
 * @param {Set<Attribute>} [filters.attributes] Keys of ATTRIBUTES.
 * @param {string} [filters.place] Id of a place: only its events.
 * @returns {CalendarEvent[]}
 */
export function filterEvents(events, { today, range = null, search = "", searchField = "", categories = new Set(), categoryGroup = new Map(), attributes = new Set(), place = "" }) {
  const { from, to } = range && !search ? range : { from: today, to: LAST_DAY };
  const matches = search ? matcher(search, searchField) : () => true;
  const tests = [...attributes].map((key) => ATTRIBUTES[key]);
  return events.filter((ev) =>
    ev.date >= today && ev.date >= from && ev.date <= to &&
    (!categories.size || categories.has(ev.category) || categories.has(/** @type {string} */ (categoryGroup.get(ev.category)))) &&
    tests.every((test) => test(ev)) &&
    (!place || ev.placeId === place) &&
    matches(ev));
}

/**
 * Applies the filter "In der Nähe".
 *
 * @param {CalendarEvent[]} events
 * @param {object} near
 * @param {import("./distance.js").Coords | null} near.origin null: no filter.
 * @param {number} near.radius In km, 0 = any distance.
 * @param {boolean} near.sort Sort each day by distance.
 * @param {(ev: CalendarEvent) => import("./distance.js").Coords | null} coordsOf
 * @param {(ev: CalendarEvent) => number | null} distanceOf
 * @returns {{ events: CalendarEvent[], noCoords: number }} noCoords: events left out
 *   because they have no coordinates.
 */
export function filterNear(events, near, coordsOf, distanceOf) {
  if (!near.origin) return { events, noCoords: 0 };
  const { kept, noCoords } = near.radius
    ? filterByRadius(events, near.origin, near.radius, coordsOf)
    : { kept: events, noCoords: 0 };
  return { events: near.sort ? sortByDistance(kept, distanceOf, (ev) => ev.date) : kept, noCoords };
}

/**
 * Categories that stay in sight in the panel: all of them, or when there are
 * more than max the ones with the most events. A single one left over stays,
 * too, as the button for the rest would take the same room.
 *
 * @param {string[]} names
 * @param {string[]} used Category of each event.
 * @param {number} max
 * @returns {Set<string>}
 */
export function frequentCategories(names, used, max) {
  if (names.length <= max + 1) return new Set(names);
  const counts = new Map(names.map((name) => [name, 0]));
  for (const name of used) counts.set(name, (counts.get(name) ?? 0) + 1);
  const byCount = [...names].sort((a, b) => /** @type {number} */ (counts.get(b)) - /** @type {number} */ (counts.get(a)));
  return new Set(byCount.slice(0, max));
}

/**
 * Switches a category on or off. Categories can form a group (categories.json
 * "group"): the group stands for all its members, so choosing it drops single
 * ones; choosing a member while its group is on narrows down to that member.
 *
 * @param {Set<string>} chosen Changed in place.
 * @param {string} name
 * @param {Map<string, string>} categoryGroup Member to group.
 * @param {string[]} members Members of the category, if it is a group.
 */
export function toggleCategory(chosen, name, categoryGroup, members) {
  const group = categoryGroup.get(name);
  if (group && chosen.has(group)) {
    chosen.delete(group);
    chosen.add(name);
    return;
  }
  if (chosen.delete(name)) return;
  chosen.add(name);
  for (const member of members) chosen.delete(member);
}
