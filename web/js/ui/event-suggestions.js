/* openLitfass – suggestions of the event search
   From two characters on: places, categories and titles, each with the number
   of upcoming events, and a last line for the search in all texts. */
import { t } from "../i18n.js";
import { ICON } from "../icons.js";
import { suggest, suggestionIndex } from "../lib/search.js";
import { state, todayISO } from "../state.js";

const MAX_PER_GROUP = 3;

/**
 * What picking a suggestion leads to.
 *
 * @typedef {object} Targets
 * @property {(id: string) => void} openPlace
 * @property {(name: string) => void} filterCategory
 * @property {(text: string, field: import("../lib/search.js").SearchField) => void} showHits
 */

let index = { events: /** @type {CalendarEvent[]} */ ([]), today: "", names: suggestionIndex([], "") };

// Built with the first suggestion, valid until the data or the day changes.
function currentNames() {
  const { events, places, categoryGroup } = state;
  const today = todayISO();
  if (index.events !== events || index.today !== today) {
    index = { events, today, names: suggestionIndex(events, today, places, categoryGroup) };
  }
  return index.names;
}

/**
 * @param {string} text
 * @param {Targets} targets
 * @returns {import("./suggest.js").Group[]} Empty without a matching name.
 */
export function eventSuggestions(text, { openPlace, filterCategory, showHits }) {
  const query = text.trim();
  const { places, categories, titles } = suggest(currentNames(), query, MAX_PER_GROUP);
  if (!places.length && !categories.length && !titles.length) return [];
  return [
    {
      label: t("search.groupPlaces"),
      // A location without a page of its own shows its events.
      entries: places.map(({ id, label, count, language }) => ({
        icon: ICON.pin, label, count: count || undefined, isContent: true, lang: language,
        pick: () => (id === undefined ? showHits(label, "location") : openPlace(id))
      }))
    },
    {
      label: t("search.groupCategories"),
      entries: categories.map(({ label, count }) => ({
        icon: state.categoryIcons.get(label) || ICON.fallback, label, count, isContent: true,
        pick: () => filterCategory(label)
      }))
    },
    {
      label: t("search.groupEvents"),
      entries: titles.map(({ label, count, language }) => ({
        icon: ICON.calendar, label, count, isContent: true, lang: language, pick: () => showHits(label, "title")
      }))
    },
    { label: "", entries: [{ icon: ICON.search, label: t("search.showAll", { query }), pick: () => showHits(query, "") }] }
  ];
}
