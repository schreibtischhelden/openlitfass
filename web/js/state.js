/* openLitfass – shared state: data, chosen filters, elements of the page
   Views and controls read it; filters.js, router.js and main.js change it. */
import { DEFAULT_DAYS, iso, namedRange, periodRange, zonedNow } from "./lib/dates.js";
import { distanceKm, eventCoords } from "./lib/distance.js";
import { filterEvents, filterNear } from "./lib/filter.js";
import { SavedList, savedKeys } from "./lib/saved-list.js";

/** @type {AppState} */
export const state = {
  // Data (data/*.json, see main.js)
  events: [],                 // sorted by date and time
  byId: new Map(),
  aliasOf: new Map(),         // former id -> id (events.json "aliases")
  generatedAt: null,
  categories: [],
  categoryIcons: new Map(),
  categoryGroup: new Map(),   // member -> group (categories.json "group")
  groupMembers: new Map(),    // group -> [members]
  places: [],
  placeTypes: [],
  placeById: new Map(),
  placeTypeIcons: new Map(),
  holidays: new Set(),
  sources: new Map(),
  site: {},
  placesFailed: false,        // the instance has places, but they did not load

  // Filters
  search: "",
  searchField: "",            // "" = all texts, title | location = exactly this one
  categoriesOn: new Set(),
  attrsOn: new Set(),
  period: "day",              // day | weekend | period
  days: DEFAULT_DAYS,         // length of the period "period"
  anchor: "",                 // first day of the period, "" = today
  freeFrom: "",               // first day of the last free period, "" = none yet
  // origin is the position of the device: only in memory, never in the
  // address, in the storage or in a request.
  near: { radius: 0, sort: false, places: false, placeRadius: 0, origin: null, locating: false, message: "" },
  placeFilter: "",            // id of a place, "" = all
  placeFeatures: new Set(),   // features the list of places is narrowed to
  placeDate: "",              // days the places must be open on, "" = any
  showUnknownHours: false,    // list places without hours although a date is chosen
  savedBy: { categoriesOn: new Set(), attrsOn: new Set(), radius: 0, date: "" }, // filters of the saved events
  placeType: "",              // chosen type in the list of places, "" = all
  placeSearch: "",            // text the list of places is searched for

  // Navigation
  view: "list",
  placeId: "",                // last place opened
  detailId: "",               // event in the detail view
  detailFrom: "list",         // view the detail view was opened from
  openedId: "",               // event the detail view was opened with, before paging
  cameFromList: false,        // "back" may use the history
  openedFromStrip: false,     // the detail view was opened in the strip of running events
  cameFromPlaces: false,
  missing: "list"             // view the address asks for when it leads to nothing
};

// The directory above js/ is the site, whatever the address of the page.
const savedEntry = savedKeys(new URL("../", import.meta.url));

/** Saved events; one list per site, see savedKeys. */
export const saved = new SavedList(savedEntry.key, () => localStorage, savedEntry.formerKeys);

/**
 * @param {string} id
 * @returns {HTMLElement} For ids that are on the page; where one may be
 *   missing, callers still check or use ?.
 */
export const $ = (id) => /** @type {HTMLElement} */ (document.getElementById(id));

/** Elements that never change, filled by bindElements. */
export const el = /** @type {AppElements} */ ({});

/** Looks up the fixed elements of index.html. */
export function bindElements() {
  for (const id of ["searchToggle", "searchBar", "searchInput", "toolbar", "categoryMenu", "dateNav", "quickFilters",
    "filterPanel", "filterSidebar", "longStrip", "activeFilters", "main", "viewList", "viewDetail", "viewAbout", "viewPlaces", "viewPlace",
    "viewMissing", "copyNotice", "navPlaces", "listHeading", "resultCount", "savedCount", "appNav"]) {
    /** @type {Record<string, HTMLElement>} */ (/** @type {unknown} */ (el))[id] = $(id);
  }
  el.header = /** @type {HTMLElement} */ (document.querySelector(".app-header"));
  el.groups = $("eventGroups");
  el.empty = $("emptyState");
  el.footer = $("siteFooter");
  el.navItems = document.querySelectorAll(".app-nav__item");
}

// The title of the page as built, before router.js sets the one of a view.
const startTitle = globalThis.document?.title ?? "";

/**
 * @param {string} [label] Name of the view; without it the title of the site.
 * @returns {string} Title of the page.
 */
export function pageTitle(label) { return label ? `${label} – ${siteName()}` : state.site.title || siteName(); }

/** @returns {string} */
export function siteName() { return state.site.name || startTitle; }

const DEFAULT_TIME_ZONE = "Europe/Berlin";

/** @returns {Date} Wall clock of the instance (instance.json "timezone"). */
export function instanceNow() { return zonedNow(state.site.timezone || DEFAULT_TIME_ZONE); }

/** @returns {string} Today at the instance, YYYY-MM-DD. */
export function todayISO() { return iso(instanceNow()); }

/** @returns {{ start: string, from: string, to: string }} See periodRange. */
export function currentRange() { return periodRange(state.period, state.anchor, todayISO(), state.days); }

/** @returns {import("./lib/feeds.js").Feeds | null} */
export function feeds() { return state.site.feeds || null; }

/** @param {CalendarEvent} ev */
function coordsOf(ev) { return eventCoords(ev, state.placeById); }

// Distances per position; a new position is a new object.
const distances = new WeakMap();

/**
 * @param {CalendarEvent} ev
 * @returns {number | null} Distance in km, null without position or coordinates.
 */
export function distanceTo(ev) {
  const { origin } = state.near;
  if (!origin) return null;
  if (!distances.has(origin)) distances.set(origin, new Map());
  const known = /** @type {Map<string, number | null>} */ (distances.get(origin));
  if (!known.has(ev.id)) {
    const coords = coordsOf(ev);
    known.set(ev.id, coords ? distanceKm(origin, coords) : null);
  }
  return /** @type {number | null} */ (known.get(ev.id));
}

/** @typedef {Pick<AppState, "search" | "searchField" | "categoriesOn" | "attrsOn" | "near" | "placeFilter">} ChosenFilters */

/**
 * @param {{ from: string, to: string } | null} range
 * @param {ChosenFilters} [filters]
 */
function filteredEvents(range, { search, searchField, categoriesOn, attrsOn, near, placeFilter } = state) {
  const found = filterEvents(state.events, {
    today: todayISO(), range, search, searchField,
    categories: categoriesOn, categoryGroup: state.categoryGroup, attributes: attrsOn, place: placeFilter
  });
  return filterNear(found, near, coordsOf, distanceTo);
}

/** @returns {CalendarEvent[]} Upcoming saved events. */
export function savedEvents() {
  const today = todayISO();
  return state.events.filter((ev) => ev.date >= today && saved.has(ev.id));
}

/**
 * @param {AppState["savedBy"]} filters
 * @returns {{ events: CalendarEvent[], noCoords: number }} Upcoming saved events the filters leave.
 */
export function savedMatching({ categoriesOn, attrsOn, radius, date }) {
  const today = todayISO();
  const found = filterEvents(savedEvents(), {
    today, range: date ? namedRange(date, today) : null,
    categories: categoriesOn, categoryGroup: state.categoryGroup, attributes: attrsOn
  });
  return filterNear(found, { origin: radius ? state.near.origin : null, radius, sort: false }, coordsOf, distanceTo);
}

/** @returns {boolean} Whether the saved events are narrowed down. */
export function isSavedFiltered() {
  const { categoriesOn, attrsOn, radius, date } = state.savedBy;
  return categoriesOn.size > 0 || attrsOn.size > 0 || Boolean(date) || Boolean(radius && state.near.origin);
}

/** @returns {boolean} Whether a filter or a search narrows the list; sorting does not. */
export function isListFiltered() {
  const { search, categoriesOn, attrsOn, near, placeFilter } = state;
  return Boolean(search || placeFilter || categoriesOn.size || attrsOn.size || (near.radius && near.origin));
}

/** Drops the filters of the saved events. */
export function clearSavedFilters() {
  state.savedBy = { categoriesOn: new Set(), attrsOn: new Set(), radius: 0, date: "" };
}

/** @returns {{ events: CalendarEvent[], noCoords: number }} Events of the list or the saved ones; see filterNear. */
export function shownEvents() {
  return state.view === "saved" ? savedMatching(state.savedBy) : filteredEvents(currentRange());
}

/** @returns {CalendarEvent[]} Events that match the filters on any day. */
export function matchingEvents() { return filteredEvents(null).events; }

/**
 * @param {ChosenFilters} filters Instead of the current ones.
 * @param {{ from: string, to: string } | null} range null: all days.
 * @returns {number} Upcoming events that match.
 */
export function countMatching(filters, range) { return filteredEvents(range, filters).events.length; }

/** @returns {CalendarEvent | undefined} First matching event after the period. */
export function nextEventAfterRange() {
  const { to } = currentRange();
  return matchingEvents().find((ev) => ev.date > to);
}

/**
 * @param {{ id: string }} place
 * @returns {CalendarEvent[]} Upcoming events at a place.
 */
export function upcomingAt(place) {
  const today = todayISO();
  return state.events.filter((ev) => ev.date >= today && ev.placeId === place.id);
}

/** @returns {Map<string, number>} Upcoming events per id of a place, only places that have some. */
export function upcomingCounts() {
  const today = todayISO();
  const counts = new Map();
  for (const { date, placeId } of state.events) {
    if (placeId && date >= today) counts.set(placeId, (counts.get(placeId) ?? 0) + 1);
  }
  return counts;
}
