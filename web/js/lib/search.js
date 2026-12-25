/* openLitfass – text search over the events
   Pure functions without DOM, so they can be tested outside the browser. The
   searched text of an event is prepared once, the query once per filter run,
   the names for the suggestions once per data set and day. Also the delay
   with which the list is rebuilt while typing. */
import { isTranslated } from "./translations.js";

/** @typedef {"" | "title" | "location"} SearchField "": anywhere in the event. */
/** @typedef {{ label: string, count: number, words: Set<string>, id?: string, isTranslated?: boolean }} SuggestionEntry
 *    words: the spellings it is found by; isTranslated: in the language of
 *    the page; id: only for a place with a page. */
/** @typedef {{ places: SuggestionEntry[], categories: SuggestionEntry[], titles: SuggestionEntry[] }} SuggestionIndex */

/**
 * Form for comparisons: lower case, no accents, ß = ss ("Musterstraße" ~
 * "musterstrasse").
 *
 * @param {unknown} s
 * @returns {string}
 */
export function fold(s) {
  return String(s || "").toLowerCase().normalize("NFD").replace(/[\u0300-\u036f]/g, "").replace(/ß/g, "ss");
}

// The words of a name, without its punctuation: "Kino-Lumen!" -> "kino lumen".
// A name of punctuation only stays as it is.
/** @param {string | undefined} name */
function wordsOf(name) {
  const folded = fold(name).trim();
  return folded.replace(/[^\p{L}\p{M}\p{N}]+/gu, " ").trim() || folded;
}

/**
 * Names with the same key count as the same: "KINO Lumen" ~ "Kino-Lumen" ~
 * "KinoLumen".
 *
 * @param {string | undefined} name
 */
export function nameKey(name) { return wordsOf(name).replaceAll(" ", ""); }

// Next to the events rather than on them: the events stay unchanged.
const texts = new WeakMap();
/** @param {CalendarEvent} ev */
function searchText(ev) {
  let text = texts.get(ev);
  if (text === undefined) {
    text = fold([ev.title, ev.description, ev.original?.title, ev.original?.description, ev.category, ev.organizer, ev.location?.name]
      .filter(Boolean).join(" "));
    texts.set(ev, text);
  }
  return text;
}

/**
 * Returns the check for a query: does it occur in the event?
 * A translated event is also found by the text it has in the language of the
 * instance.
 *
 * @param {string} query
 * @param {SearchField} [field] With a field: is that its title or location,
 *   apart from the spelling?
 * @returns {(ev: CalendarEvent) => boolean}
 */
export function matcher(query, field = "") {
  if (field) {
    const key = nameKey(query);
    return (ev) => (field === "title" ? [ev.title, ev.original?.title] : [ev.location?.name]).some((name) => nameKey(name) === key);
  }
  const q = fold(query);
  return (ev) => searchText(ev).includes(q);
}

/** @param {Map<string, SuggestionEntry>} pool @param {string | undefined} label @param {boolean} [isPageLanguage] */
function count(pool, label, isPageLanguage = false) {
  const key = nameKey(label);
  if (!label || !key) return;
  const entry = pool.get(key) ?? { label, count: 0, words: new Set(), ...(isPageLanguage && { isTranslated: true }) };
  entry.count++;
  entry.words.add(wordsOf(label));
  pool.set(key, entry);
}

/**
 * The places with a page, also found by the locations of their events, then
 * the other locations.
 *
 * @param {CalendarEvent[]} events
 * @param {{ id: string, name: string }[]} places
 * @returns {SuggestionEntry[]}
 */
function placeEntries(events, places) {
  /** @type {Map<string, SuggestionEntry>} */
  const pages = new Map(places.map(({ id, name }) => [id, { id, label: name, count: 0, words: new Set([wordsOf(name)]) }]));
  const covered = new Set(places.map(({ name }) => nameKey(name)));
  for (const { placeId, location } of events) {
    const page = placeId ? pages.get(placeId) : undefined;
    if (!page) continue;
    page.count++;
    if (!location?.name) continue;
    page.words.add(wordsOf(location.name));
    covered.add(nameKey(location.name));
  }
  /** @type {Map<string, SuggestionEntry>} */
  const others = new Map();
  for (const { location } of events) if (!covered.has(nameKey(location?.name))) count(others, location?.name);
  return [...pages.values(), ...others.values()];
}

/**
 * All names the search can suggest, with the number of events from today on.
 * Names that differ only in case, spaces and punctuation are one entry, under
 * the spelling of the first event.
 *
 * @param {CalendarEvent[]} events
 * @param {string} today YYYY-MM-DD
 * @param {{ id: string, name: string }[]} [places] Places with a page.
 * @param {Map<string, string>} [categoryGroup] Category to group; an event
 *   counts for both.
 * @returns {SuggestionIndex}
 */
export function suggestionIndex(events, today, places = [], categoryGroup = new Map()) {
  const upcoming = events.filter((ev) => ev.date >= today);
  const categories = new Map();
  const titles = new Map();
  for (const ev of upcoming) {
    count(categories, ev.category);
    count(categories, categoryGroup.get(ev.category));
    count(titles, ev.title, isTranslated(ev, "title"));
  }
  return { places: placeEntries(upcoming, places), categories: [...categories.values()], titles: [...titles.values()] };
}

/**
 * Matching suggestions from the index, from two characters on.
 *
 * @param {SuggestionIndex} index
 * @param {string} query
 * @param {number} max Highest number per kind.
 * @returns {SuggestionIndex}
 */
export function suggest(index, query, max) {
  const q = wordsOf(query);
  if (q.length < 2) return { places: [], categories: [], titles: [] };
  // By its label before by another spelling, such as the location of an event.
  const rankOf = (/** @type {SuggestionEntry} */ { label, words }) => {
    const own = wordsOf(label);
    if (own.startsWith(q)) return 0;
    if (own.includes(` ${q}`)) return 1;
    if (own.includes(q)) return 2;
    return [...words].some((other) => other.includes(q)) ? 3 : Infinity;
  };
  const best = (/** @type {SuggestionEntry[]} */ entries) => entries
    .map((entry) => ({ entry, rank: rankOf(entry) }))
    .filter(({ rank }) => rank < Infinity)
    .sort((a, b) => a.rank - b.rank || b.entry.count - a.entry.count || a.entry.label.localeCompare(b.entry.label, "de"))
    .slice(0, max)
    .map(({ entry }) => entry);
  return { places: best(index.places), categories: best(index.categories), titles: best(index.titles) };
}

/**
 * Calls fn only after `delay` ms without a new schedule().
 *
 * @param {() => void} fn
 * @param {number} delay
 * @returns {{ schedule: () => void, flush: () => void, pending: () => boolean, cancel: () => void }}
 *   cancel() drops the waiting call, flush() runs it at once.
 */
export function debounce(fn, delay) {
  let timer = /** @type {ReturnType<typeof setTimeout> | null} */ (null);
  function cancel() {
    clearTimeout(timer ?? undefined);
    timer = null;
  }
  function run() {
    cancel();
    fn();
  }
  return {
    schedule() {
      cancel();
      timer = setTimeout(run, delay);
    },
    flush() {
      if (timer !== null) run();
    },
    pending: () => timer !== null,
    cancel
  };
}

/**
 * The entry of a list that the arrow keys select next.
 *
 * @param {number} active Selected entry, -1 for none.
 * @param {1 | -1} step Arrow down or up.
 * @param {number} count Number of entries, at least one.
 * @returns {number} Wraps at both ends; with none selected, down starts at the
 *   first and up at the last entry.
 */
export function nextIndex(active, step, count) {
  if (active < 0) return step > 0 ? 0 : count - 1;
  return (active + step + count) % count;
}
