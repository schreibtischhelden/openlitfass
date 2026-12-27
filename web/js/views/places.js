/* openLitfass – list of places (data/places.json)
   Grouped by type; the chips and the search narrow it down. The search field
   in the header and the sorting by distance belong to filters.js. */
import { placeAddress } from "../address.js";
import { locale, t } from "../i18n.js";
import { ICON, svg } from "../icons.js";
import { namedRange } from "../lib/dates.js";
import { distanceKm, filterByRadius, validCoords } from "../lib/distance.js";
import { addressWithoutName, distanceText, hoursTodayText } from "../lib/format.js";
import { hoursToday } from "../lib/hours.js";
import { fillHtml, html, joinHtml, setHtml } from "../lib/html.js";
import { findPlaces, openPlaces, sortPlaces, withFeatures } from "../lib/places.js";
import { $, el, instanceNow, state, todayISO, upcomingCounts } from "../state.js";
import { DATE_LABELS } from "../ui/active-filters.js";
import { ATTRS, placeFeatures } from "../ui/cards.js";
import { focusKey, restoreFocus } from "../ui/focus.js";
import { contentLang, filterChip, inContent, setPressed } from "../ui/markup.js";
import { messageHtml } from "../ui/message.js";
import { canLocate, syncNearMenu } from "../ui/near.js";
import { mountPlacesMap, pointsOf, syncPlacesMap } from "../ui/places-map.js";

/** @typedef {{ counts: Map<string, number>, now: Date }} Facts */

/** @param {Place} place */
function distanceOf({ lat, lon }) {
  const { places: isOn, origin } = state.near;
  const coords = isOn && origin ? validCoords(lat, lon) : null;
  return coords && origin ? distanceKm(origin, coords) : null;
}

/**
 * @param {Place} place
 * @param {Date} now
 */
function hoursLine({ hoursRules }, now) {
  return hoursRules?.length ? hoursTodayText(hoursToday(hoursRules, now, state.holidays)) : "";
}

// The lines always come in this order; a fact that is missing leaves its line out.
/**
 * @param {Place} place
 * @param {Facts} facts
 */
function placeCard(place, { counts, now }) {
  const count = counts.get(place.id) ?? 0;
  const distance = distanceOf(place);
  const where = [
    distance === null ? "" : distanceText(distance), inContent(addressWithoutName(place.address ?? "", place.name))
  ].filter(Boolean);
  const lines = /** @type {[string[], string | import("../lib/html.js").Html][]} */ ([
    [ICON.pin, where.length ? joinHtml(where, " · ") : ""],
    [ICON.clock, hoursLine(place, now)],
    [ICON.calendar, count ? t("place.upcomingCount", { count }) : ""]
  ]).filter(([, text]) => text);
  return html`<li><a class="event-card place-card" href="${placeAddress(place.id)}">
    <div class="event-card__body"><h3 class="event-card__title"${contentLang()}>${place.name}</h3>${
      lines.map(([icon, text]) => html`<p class="place-card__line">${svg(icon)}<span>${text}</span></p>`)}${
      placeFeatures(place.features)}</div></a></li>`;
}

/**
 * @param {Place[]} places
 * @returns {{ places: Place[], unknownHours: number }} Those open on the
 *   chosen days; unknownHours: places without hours, left out unless asked for.
 */
function onDate(places) {
  if (!state.placeDate) return { places, unknownHours: 0 };
  const { open, unknown } = openPlaces(places, namedRange(state.placeDate, todayISO()), state.holidays);
  return { places: state.showUnknownHours ? [...open, ...unknown] : open, unknownHours: unknown.length };
}

/** Places that match the search, the chosen type, the features, the distance and the date. */
function matchingPlaces() {
  const found = withFeatures(findPlaces(state.places, state.placeSearch), state.placeFeatures)
    .filter((place) => !state.placeType || place.type === state.placeType);
  const { placeRadius: radius, origin } = state.near;
  if (!radius || !origin) return { ...onDate(found), noCoords: 0, radius: 0 };
  const { kept, noCoords } = filterByRadius(found, origin, radius, ({ lat, lon }) => validCoords(lat, lon));
  return { ...onDate(kept), noCoords, radius };
}

const shownPlaces = () => matchingPlaces().places;

/**
 * @param {import("../lib/html.js").Html | string} attribute
 * @param {string} label
 * @param {string[]} icon
 */
function removeChip(attribute, label, icon) {
  const text = `${label} – ${t("common.remove")}`;
  return html`<button type="button" class="chip chip--remove" ${attribute} title="${text}" aria-label="${text}">${
    svg(icon)}<span>${label}</span>${svg(ICON.clear)}</button>`;
}

// The chips of what a command chose, and what the distance leaves out.
/** @param {number} radius @param {number} noCoords */
function filtersHtml(radius, noCoords) {
  const chips = ATTRS.filter(({ key }) => state.placeFeatures.has(/** @type {import("../lib/filter.js").Attribute} */ (key)))
    .map(({ key, label, icon }) => removeChip(html`data-remove-place-feature="${key}"`, label, icon));
  if (radius) chips.push(removeChip("data-remove-place-radius", t("near.radiusLong", { km: radius }), ICON.near));
  if (state.placeDate) chips.push(removeChip("data-remove-place-date", DATE_LABELS[state.placeDate](), ICON.calendar));
  return html`${chips}${noCoords ? html`<p class="fp-hint">${t("place.hiddenNoCoords", { count: noCoords })}</p>` : ""}`;
}

const usedTypes = () => state.placeTypes.filter((type) => state.places.some((place) => place.type === type.name));

/** @param {Place[]} places */
function groupsHtml(places) {
  const facts = { counts: upcomingCounts(), now: instanceNow() };
  const sorted = sortPlaces(places, { hasEvents: (place) => facts.counts.has(place.id), distanceOf, locale });
  return html`${usedTypes().map(({ name }) => {
    const members = sorted.filter((place) => place.type === name);
    return members.length ? html`<section class="place-group"><h2 class="day-heading"${contentLang()}>${name}</h2>
      <ul class="place-list">${members.map((place) => placeCard(place, facts))}</ul></section>` : "";
  })}`;
}

// Only a search or a filter finds nothing: every type on offer has places.
/** @param {boolean} isFiltered */
function emptyMessage(isFiltered) {
  const { placeSearch: term, placeType } = state;
  if (!term && isFiltered) {
    return { title: t("place.noneFiltered"), hint: t("place.noneFilteredHint"), action: { label: t("place.showAll"), id: "placesReset" } };
  }
  return {
    title: placeType ? fillHtml(t("place.noneFoundOfType", { term }), { type: inContent(placeType) }) : t("place.noneFound", { term }),
    hint: t("place.noneFoundHint"),
    action: { label: t("place.showAll"), id: "placesReset" }
  };
}

// What the cards say about the current time, see refreshPlaces.
let shownStatus = "";
let spoken = "";
function timeStatus() {
  const now = instanceNow();
  return [todayISO(), ...state.places.map((place) => hoursLine(place, now))].join("\n");
}

// What the date leaves out, below the places, and the way to them.
/** @param {number} count */
function unknownHoursHtml(count) {
  if (!count) return "";
  const shown = state.showUnknownHours;
  const text = shown ? t("place.unknownHoursShown", { count }) : t("place.unknownHours", { count });
  const action = shown ? t("place.hideUnknownHours") : t("place.showUnknownHours");
  return html`<p class="static-more">${text}
    <button type="button" class="link-btn" id="placesUnknown">${action}</button></p>`;
}

/** Draws the cards again after the search, the type or the order has changed. */
export function drawPlaces() {
  const { places, noCoords, radius, unknownHours } = matchingPlaces();
  $("placesHeading").textContent = `${t("place.heading")} (${places.length})`;
  setHtml($("placeFilters"), filtersHtml(radius, noCoords));
  const message = places.length ? null : emptyMessage(radius > 0 || state.placeFeatures.size > 0 || Boolean(state.placeDate));
  // Only what is new is announced.
  const status = message ? html`${message.title}` : html`${t("place.count", { count: places.length })}`;
  if (String(status) !== spoken) setHtml($("placeCount"), status);
  spoken = String(status);
  setHtml($("placeGroups"), html`${message ? html`<div class="empty-state">${messageHtml(message)}</div>` : groupsHtml(places)}${
    unknownHoursHtml(unknownHours)}`);
  shownStatus = timeStatus();
  syncPlacesMap($("placesMap"), places);
}

/** Brings the opening hours and the numbers of events up to date. */
export function refreshPlaces() {
  if (timeStatus() === shownStatus) return;
  const groups = $("placeGroups");
  const key = focusKey(groups);
  drawPlaces();
  if (key) restoreFocus(groups, key);
}

/** Draws the page. */
export function renderPlaces() {
  const types = usedTypes();
  if (!types.some((type) => type.name === state.placeType)) state.placeType = "";
  const hasCoords = pointsOf(state.places).length > 0;
  setHtml(el.viewPlaces, html`
    <h1 class="page-heading" id="placesHeading">${t("place.heading")}</h1>
    <div class="fp-chips place-types" role="group" aria-label="${t("place.heading")}">${
      filterChip("place-type", "", t("place.all"), ICON.pin)}${
      types.map((type) => filterChip("place-type", type.name, type.name, type.icon))}</div>
    ${hasCoords && canLocate() ? html`<div class="place-order">${filterChip("near", "places", t("near.sort"), ICON.sort)}
      <p class="fp-hint" id="placeNearHint" aria-live="polite"></p></div>` : ""}
    <div class="active-filters" id="placeFilters"></div>
    <div class="map-snippet places-map" id="placesMap" hidden></div>
    <p class="sr-only" id="placeCount" role="status"></p>
    <div id="placeGroups"></div>`);
  spoken = "";
  choosePlaceType(state.placeType);
  syncNearMenu();
  mountPlacesMap($("placesMap"), state.places, shownPlaces);
}

// Leaves the chips where they are: the chosen one has the keyboard focus.
/** @param {string} name A type, "" for all. */
export function choosePlaceType(name) {
  state.placeType = name;
  for (const chip of /** @type {NodeListOf<HTMLElement>} */ (el.viewPlaces.querySelectorAll("[data-place-type]"))) {
    setPressed(chip, chip.dataset.placeType === name);
  }
  drawPlaces();
}

/** Binds the type filter and the cards. */
export function bindPlaces() {
  el.viewPlaces.addEventListener("click", (e) => {
    const target = /** @type {Element} */ (e.target);
    if (target.closest(".place-card, .places-map__point")) state.cameFromPlaces = true;
    const chip = /** @type {HTMLElement | null} */ (target.closest("[data-place-type]"));
    if (chip) choosePlaceType(/** @type {string} */ (chip.dataset.placeType));
  });
}
