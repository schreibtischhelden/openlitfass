/* openLitfass – text search over the events
   Pure functions without DOM, so they can be tested outside the browser. The
   searched text of an event is prepared once, the query once per filter run,
   the names for the suggestions once per data set and day. Also the delay
   with which the list is rebuilt while typing. */

/** @typedef {{ key: string, label: string, count: number }} SuggestionEntry */
/** @typedef {{ place: SuggestionEntry[], type: SuggestionEntry[], name: SuggestionEntry[] }} SuggestionIndex */
/** @typedef {{ type: keyof SuggestionIndex, label: string, count: number }} Suggestion */

/**
 * Form for comparisons: lower case, no accents, ß = ss ("Weißensee" ~
 * "weissensee").
 *
 * @param {unknown} s
 * @returns {string}
 */
export function fold(s) {
  return String(s || "").toLowerCase().normalize("NFD").replace(/[\u0300-\u036f]/g, "").replace(/ß/g, "ss");
}

// Next to the events rather than on them: the events stay unchanged.
const texts = new WeakMap();
/** @param {CalendarEvent} ev */
function searchText(ev) {
  let text = texts.get(ev);
  if (text === undefined) {
    text = fold([ev.title, ev.description, ev.category, ev.organizer, ev.location?.name]
      .filter(Boolean).join(" "));
    texts.set(ev, text);
  }
  return text;
}

/**
 * Returns the check for a query: does it occur in the event?
 *
 * @param {string} query
 * @returns {(ev: CalendarEvent) => boolean}
 */
export function matcher(query) {
  const q = fold(query);
  return (ev) => searchText(ev).includes(q);
}

// "KINO" -> "Kino": makes capitals from place names readable.
/** @param {string} w */
function niceWord(w) {
  return w.length > 3 && w === w.toUpperCase() ? w[0] + w.slice(1).toLowerCase() : w;
}

/**
 * All names the search can suggest, with the number of events from today on:
 * places (and their single words), types and titles.
 *
 * @param {CalendarEvent[]} events
 * @param {string} today YYYY-MM-DD
 * @returns {SuggestionIndex}
 */
export function suggestionIndex(events, today) {
  /** @type {Record<"place" | "type" | "name", Map<string, SuggestionEntry>>} */
  const pools = { place: new Map(), type: new Map(), name: new Map() };
  const add = (/** @type {Map<string, SuggestionEntry>} */ pool, /** @type {string | undefined} */ label) => {
    if (!label) return;
    const key = fold(label);
    const hit = pool.get(key);
    if (hit) hit.count++;
    else pool.set(key, { key, label, count: 1 });
  };
  for (const ev of events) {
    if (ev.date < today) continue;
    const place = ev.location?.name;
    add(pools.place, place);
    if (place) {
      // Single words only when the name has several.
      const words = new Set(place.split(/[\s,/–-]+/).filter((w) => w.length >= 4));
      if (words.size > 1) for (const w of words) add(pools.place, niceWord(w));
    }
    add(pools.type, ev.category);
    add(pools.name, ev.title);
  }
  return { place: [...pools.place.values()], type: [...pools.type.values()], name: [...pools.name.values()] };
}

/**
 * Matching suggestions from the index, from two characters on.
 *
 * @param {SuggestionIndex} index
 * @param {string} query
 * @param {{ key: "place" | "type" | "name", max: number }[]} types Order and
 *   highest number per kind.
 * @returns {Suggestion[]}
 */
export function suggest(index, query, types) {
  const q = fold(query.trim());
  if (q.length < 2) return [];
  const rank = (/** @type {SuggestionEntry} */ e) => (e.key.startsWith(q) ? 0 : e.key.includes(` ${q}`) ? 1 : 2);
  return types.flatMap((t) => index[t.key]
    .filter((e) => e.key.includes(q))
    .sort((a, b) => rank(a) - rank(b) || b.count - a.count || a.label.localeCompare(b.label, "de"))
    .slice(0, t.max)
    .map((e) => ({ type: t.key, label: e.label, count: e.count })));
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
