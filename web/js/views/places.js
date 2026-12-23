/* openLitfass – list of places (data/places.json) */
import { t } from "../i18n.js";
import { ICON, svg } from "../icons.js";
import { escapeHtml } from "../lib/html.js";
import { el, state, upcomingAt } from "../state.js";
import { placeTypeLabel } from "../ui/cards.js";

/**
 * @param {string} type
 * @param {string} label
 * @param {string[]} icon
 */
function typeChip(type, label, icon) {
  const isOn = state.placeType === type;
  return `<button type="button" class="chip${isOn ? " is-active" : ""}" data-place-type="${escapeHtml(type)}" aria-pressed="${isOn}">` +
    `${svg(icon)}<span>${escapeHtml(label)}</span></button>`;
}

/** @param {Place} place */
function placeCard(place) {
  const count = upcomingAt(place).length;
  return `<li><a class="event-card place-card" href="#ort/${encodeURIComponent(place.id)}">` +
    `<div class="event-card__body">${placeTypeLabel(place.type)}` +
    `<h3 class="event-card__title">${escapeHtml(place.name)}</h3>` +
    `<p class="event-card__meta">${place.address ? `<span>${svg(ICON.pin)} ${escapeHtml(place.address)}</span>` : ""}` +
    `${count ? `<span class="place-count">${t("list.eventCount", { count })}</span>` : ""}</p></div></a></li>`;
}

/** @param {string} type */
function groupHtml(type) {
  const places = state.places.filter((place) => place.type === type);
  return `<section class="place-group"><h2 class="day-heading">${escapeHtml(type)}</h2>` +
    `<ul class="place-list">${places.map(placeCard).join("")}</ul></section>`;
}

/** Draws the places, grouped by type. */
export function renderPlaces() {
  const types = state.placeTypes.filter((type) => state.places.some((place) => place.type === type.name));
  if (!types.some((type) => type.name === state.placeType)) state.placeType = "";
  const chips = [typeChip("", t("place.all"), ICON.pin), ...types.map((type) => typeChip(type.name, type.name, type.icon))];
  const shown = types.filter((type) => !state.placeType || type.name === state.placeType);
  el.viewPlaces.innerHTML =
    `<h1 class="sr-only" id="placesHeading">${t("place.heading")}</h1>` +
    `<div class="fp-chips place-types" role="group" aria-label="${t("place.heading")}">${chips.join("")}</div>` +
    shown.map((type) => groupHtml(type.name)).join("");
}

/** Binds the type filter and the cards. */
export function bindPlaces() {
  el.viewPlaces.addEventListener("click", (e) => {
    const target = /** @type {Element} */ (e.target);
    if (target.closest(".place-card")) state.cameFromPlaces = true;
    const chip = /** @type {HTMLElement | null} */ (target.closest("[data-place-type]"));
    if (!chip) return;
    state.placeType = /** @type {string} */ (chip.dataset.placeType);
    renderPlaces();
  });
}
