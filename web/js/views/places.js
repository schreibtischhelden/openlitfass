/* openLitfass – list of places (data/places.json) */
import { t } from "../i18n.js";
import { ICON, svg } from "../icons.js";
import { html, setHtml } from "../lib/html.js";
import { $, el, state, upcomingAt } from "../state.js";
import { placeTypeLabel } from "../ui/cards.js";
import { contentLang, setPressed } from "../ui/markup.js";

/**
 * @param {string} type
 * @param {string} label
 * @param {string[]} icon
 */
function typeChip(type, label, icon) {
  const isOn = state.placeType === type;
  return html`<button type="button" class="chip${isOn ? " is-active" : ""}" data-place-type="${type}" aria-pressed="${isOn}">${
    svg(icon)}<span${type ? contentLang() : ""}>${label}</span></button>`;
}

/** @param {Place} place */
function placeCard(place) {
  const count = upcomingAt(place).length;
  return html`<li><a class="event-card place-card" href="#ort/${encodeURIComponent(place.id)}">
    <div class="event-card__body">${placeTypeLabel(place.type)}
      <h3 class="event-card__title"${contentLang()}>${place.name}</h3>
      <p class="event-card__meta">${place.address ? html`<span${contentLang()}>${svg(ICON.pin)} ${place.address}</span>` : ""}${
        count ? html`<span class="place-count">${t("list.eventCount", { count })}</span>` : ""}</p></div></a></li>`;
}

/** @param {string} type */
function groupHtml(type) {
  const places = state.places.filter((place) => place.type === type);
  return html`<section class="place-group"><h2 class="day-heading"${contentLang()}>${type}</h2>
    <ul class="place-list">${places.map(placeCard)}</ul></section>`;
}

const usedTypes = () => state.placeTypes.filter((type) => state.places.some((place) => place.type === type.name));

/** @param {PlaceType[]} types */
function groupsHtml(types) {
  return html`${types.filter((type) => !state.placeType || type.name === state.placeType).map((type) => groupHtml(type.name))}`;
}

/** Draws the places, grouped by type. */
export function renderPlaces() {
  const types = usedTypes();
  if (!types.some((type) => type.name === state.placeType)) state.placeType = "";
  const chips = [typeChip("", t("place.all"), ICON.pin), ...types.map((type) => typeChip(type.name, type.name, type.icon))];
  setHtml(el.viewPlaces, html`
    <h1 class="page-heading" id="placesHeading">${t("place.heading")}</h1>
    <div class="fp-chips place-types" role="group" aria-label="${t("place.heading")}">${chips}</div>
    <div id="placeGroups">${groupsHtml(types)}</div>`);
}

// Leaves the chips where they are: the chosen one has the keyboard focus.
/** @param {string} name */
function choosePlaceType(name) {
  state.placeType = name;
  for (const chip of /** @type {NodeListOf<HTMLElement>} */ (el.viewPlaces.querySelectorAll("[data-place-type]"))) {
    setPressed(chip, chip.dataset.placeType === name);
  }
  setHtml($("placeGroups"), groupsHtml(usedTypes()));
}

/** Binds the type filter and the cards. */
export function bindPlaces() {
  el.viewPlaces.addEventListener("click", (e) => {
    const target = /** @type {Element} */ (e.target);
    if (target.closest(".place-card")) state.cameFromPlaces = true;
    const chip = /** @type {HTMLElement | null} */ (target.closest("[data-place-type]"));
    if (chip) choosePlaceType(/** @type {string} */ (chip.dataset.placeType));
  });
}
