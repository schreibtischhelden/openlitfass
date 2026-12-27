/* openLitfass – what the list says when it has no events
   The cause decides about the way out. The buttons are bound in filters.js. */
import { listAddress } from "../address.js";
import { t } from "../i18n.js";
import { dayHeading } from "../lib/format.js";
import { fillHtml, joinHtml } from "../lib/html.js";
import { findPlaces } from "../lib/places.js";
import { countMatching, currentRange, instanceNow, isSavedFiltered, matchingEvents, saved, savedEvents, state } from "../state.js";
import { ATTRS } from "../ui/cards.js";
import { inContent } from "../ui/markup.js";

/** @typedef {import("../ui/message.js").Message} Message */

const showEvents = () => ({ label: t("list.showEvents"), href: listAddress() });
const resetFilters = () => ({ label: t("filter.reset"), id: "emptyReset" });

// The filters that can leave events out, by name; sorting cannot.
function filterNames() {
  const { near } = state;
  const place = state.placeById.get(state.placeFilter);
  return [
    ...(place ? [inContent(place.name)] : []),
    ...[...state.categoriesOn].map((name) => inContent(name)),
    ...(near.radius ? [t("near.radiusLong", { km: near.radius })] : []),
    ...ATTRS.filter(({ key }) => state.attrsOn.has(key)).map(({ label }) => label)
  ];
}

// The names may need a mark for their language, so t leaves {filters} in the
// text and the markup goes in here.
/**
 * @param {string} text
 * @param {(string | import("../lib/html.js").Html | undefined)[]} filters
 */
const withFilters = (text, filters) => fillHtml(text, { filters: joinHtml(filters, ", ") });

/** @returns {Message} */
function savedMessage() {
  if (isSavedFiltered() && savedEvents().length) {
    return { title: t("list.emptySavedFiltered"), hint: t("list.emptySavedFilteredHint"), action: resetFilters() };
  }
  if (saved.count(() => true) > 0) return { title: t("list.emptySavedPast"), hint: t("list.emptySavedPastHint"), action: showEvents() };
  return { title: t("list.emptySaved"), hint: t("list.emptySavedHint"), action: showEvents() };
}

/** @returns {Message} */
function searchMessage() {
  const query = state.search;
  const filters = filterNames();
  const withoutFilters = filters.length
    ? countMatching({ ...state, categoriesOn: new Set(), attrsOn: new Set(), placeFilter: "", near: { ...state.near, radius: 0 } }, null) : 0;
  if (withoutFilters) {
    return {
      title: withFilters(t("search.emptyFiltered", { query }), filters),
      hint: t("search.emptyFilteredHint", { count: withoutFilters }), action: resetFilters()
    };
  }
  const title = t("search.empty", { query });
  const places = findPlaces(state.places, query).length;
  if (places) return { title, hint: t("search.emptyPlacesHint", { count: places }), action: { label: t("search.showPlaces"), id: "emptyPlaces" } };
  return { title, hint: t("place.noneFoundHint"), action: { label: t("search.clear"), id: "emptySearch" } };
}

/** @returns {Message} For a period without events. */
function periodMessage() {
  const filters = filterNames();
  const matching = matchingEvents();
  if (!matching.length) {
    if (filters.length) return { title: withFilters(t("list.emptyFiltered"), filters), hint: t("list.emptyFilteredHint"), action: resetFilters() };
    return { title: t("list.emptyNoData"), hint: t("list.emptyNoDataHint"), action: { label: t("list.checkAgain"), isReload: true } };
  }
  const title = filters.length ? withFilters(t("list.emptyRangeFiltered"), filters) : t("list.emptyRange");
  const { to } = currentRange();
  const next = matching.find((ev) => ev.date > to);
  // Beyond the last event.
  if (!next) return { title, hint: t("list.emptyLateHint"), action: { label: t("list.showToday"), id: "emptyToday" } };
  const day = dayHeading(next.date, instanceNow());
  return {
    title, hint: filters.length ? t("list.nextMatchingDay", { day }) : t("list.nextDay", { day }),
    action: { label: t("list.showNext"), id: "emptyNext" }
  };
}

/** @returns {Message} Why the current list is empty and what helps. */
export function emptyListMessage() {
  if (state.view === "saved") return savedMessage();
  return state.search ? searchMessage() : periodMessage();
}
