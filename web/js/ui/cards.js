/* openLitfass – event cards, their star and the strip of running events */
import { eventAddress } from "../address.js";
import { t } from "../i18n.js";
import { ICON, svg } from "../icons.js";
import { minutes, timeState } from "../lib/dates.js";
import { ATTRIBUTES } from "../lib/filter.js";
import { distanceText, priceText } from "../lib/format.js";
import { html, setHtml } from "../lib/html.js";
import { requestPersistence } from "../lib/saved-list.js";
import { languageOf } from "../lib/translations.js";
import { distanceTo, el, saved, state } from "../state.js";
import { contentLang, setPressed } from "./markup.js";

/**
 * Attributes of an event, in the order of the filter panel.
 *
 * @type {{ key: import("../lib/filter.js").Attribute, label: string, icon: string[] }[]}
 */
export const ATTRS = [
  { key: "free", label: t("attribute.free"), icon: ICON.free },
  { key: "family", label: t("attribute.family"), icon: ICON.family },
  { key: "ticket", label: t("attribute.ticket"), icon: ICON.ticket },
  { key: "registration", label: t("attribute.registration"), icon: ICON.registration }
];

/**
 * @param {Place["features"]} features Of a place.
 * @returns {import("../lib/html.js").Html | ""}
 */
export function placeFeatures(features) {
  if (!features?.length) return "";
  const own = ATTRS.filter(({ key }) => features.includes(/** @type {import("../lib/filter.js").Attribute} */ (key)));
  return html`<p class="place-features">${own.map(({ label, icon }) => html`<span>${svg(icon)}${label}</span>`)}</p>`;
}

/**
 * @param {string | undefined} category
 * @returns {import("../lib/html.js").Html | ""}
 */
export function categoryLabel(category) {
  if (!category) return "";
  return html`<span class="category-label"${contentLang()}>${svg(state.categoryIcons.get(category) || ICON.fallback)}${category}</span>`;
}

/**
 * @param {string} type
 * @returns {import("../lib/html.js").Html}
 */
export function placeTypeLabel(type) {
  return html`<span class="category-label"${contentLang()}>${svg(state.placeTypeIcons.get(type) || ICON.pin)}${type}</span>`;
}

/**
 * Postponed is cancelled for this day, only with another name: the back end
 * always sets both.
 *
 * @param {{ postponed?: boolean }} ev
 * @returns {string}
 */
export function cancelLabel(ev) { return ev.postponed ? t("event.postponed") : t("event.cancelled"); }

/** @param {CalendarEvent} ev */
function metaHtml(ev) {
  const meta = [];
  if (ev.location?.name) meta.push(html`<span${contentLang(languageOf(ev))}>${svg(ICON.pin)} ${ev.location.name}</span>`);
  const distance = distanceText(distanceTo(ev));
  if (distance) meta.push(html`<span class="event-distance"><span class="sr-only">${t("distance.label")}: </span>${distance}</span>`);
  const price = priceText(ev.price);
  if (price) meta.push(html`<span class="event-price">${price}</span>`);
  for (const a of ATTRS) {
    if (a.key !== "free" && ATTRIBUTES[a.key](ev)) meta.push(html`<span role="img" title="${a.label}" aria-label="${a.label}">${svg(a.icon)}</span>`);
  }
  return meta;
}

// Cancelled events stay in the list, so that people who meant to go learn of
// it. The badge is text, not only a colour. Cancelled wins over the time
// status, sold out only counts while the event takes place.
/**
 * @param {CalendarEvent} ev
 * @param {ReturnType<typeof timeState>} status
 */
function badgesHtml(ev, status) {
  const badge = ev.cancelled ? html`<span class="cancelled-badge">${cancelLabel(ev)}</span>`
    : ev.soldOut ? html`<span class="soldout-badge">${t("event.soldOut")}</span>` : "";
  if (status === "running") return html`<span class="running-badge">${t("event.running")}</span>${badge}`;
  if (status === "ended") return html`<span class="ended-badge">${t("event.ended")}</span>${badge}`;
  return html`${badge}`;
}

const cardStatus = (/** @type {CalendarEvent} */ ev, /** @type {Date} */ now) => (ev.cancelled ? "" : timeState(ev, now));

/**
 * @param {CalendarEvent} ev
 * @param {ReturnType<typeof timeState>} status
 */
function cardClass(ev, status) {
  return `event-card${ev.cancelled ? " event-card--cancelled" : ""}${status ? ` event-card--${status}` : ""}`;
}

/** @param {CalendarEvent} ev */
function timeHtml(ev) {
  if (!ev.startTime) return html`<small>${t("time.allDay")}</small>`;
  return html`${ev.startTime}${ev.endTime ? html`<small>– ${ev.endTime}</small>` : ""}`;
}

/**
 * Card of an event with its star next to (not inside) the link.
 *
 * @param {CalendarEvent} ev
 * @param {Date} now Read once for all cards: instanceNow is slow.
 * @param {string} today
 * @returns {import("../lib/html.js").Html}
 */
export function cardHtml(ev, now, today) {
  const status = cardStatus(ev, now);
  const start = ev.date === today ? html` data-start="${minutes(ev.startTime) ?? -1}"` : ""; // for scrollToNow
  const isSaved = saved.has(ev.id);
  const action = isSaved ? t("event.unsave") : t("event.save");
  return html`<li class="event-item"><a class="${cardClass(ev, status)}"${start} href="${eventAddress(ev.id)}">
    <div class="event-card__time">${timeHtml(ev)}</div>
    <div class="event-card__body"><span data-badges>${badgesHtml(ev, status)}</span>${categoryLabel(ev.category)}
      <h3 class="event-card__title"${contentLang(languageOf(ev, "title"))}>${ev.title}</h3>
      <p class="event-card__meta">${metaHtml(ev)}</p></div></a>
    <button type="button" class="card-star${isSaved ? " is-active" : ""}" data-star="${ev.id}"
      aria-pressed="${isSaved}" aria-label="${action}: ${ev.title}"
      title="${action}">${svg(ICON.star)}</button></li>`;
}

/**
 * Strip with the events that still run above the place where the list opens,
 * see runningStrip. It goes into an item of the list of today (views/list.js)
 * and scrolls with the list.
 *
 * @param {CalendarEvent[]} events
 * @returns {import("../lib/html.js").Html}
 */
export function stripHtml(events) {
  const items = events.map((ev) => {
    const time = !ev.startTime ? t("time.allDay") : ev.endTime ? `${ev.startTime}–${ev.endTime}` : ev.startTime;
    return html`<li><a class="long-strip__item" href="${eventAddress(ev.id)}">
      <span class="long-strip__time">${time}</span>
      <span class="long-strip__title"${contentLang(languageOf(ev, "title"))}>${ev.title}</span></a></li>`;
  });
  return html`<ul class="long-strip" aria-label="${t("list.longRunning")}">${items}</ul>`;
}

/**
 * Brings the time status of a card up to date, and touches the card only when
 * the status changed.
 *
 * @param {HTMLElement} card The link, see cardHtml.
 * @param {CalendarEvent} ev
 * @param {Date} now
 */
export function updateCardStatus(card, ev, now) {
  const status = cardStatus(ev, now);
  const className = cardClass(ev, status);
  if (card.className === className) return;
  card.className = className;
  setHtml(/** @type {Element} */ (card.querySelector("[data-badges]")), badgesHtml(ev, status));
}

/** Shows how many events are saved. */
export function syncSavedCount() {
  const n = saved.count((id) => state.byId.has(id));
  el.savedCount.hidden = n === 0;
  el.savedCount.textContent = String(n);
}

/**
 * Switches a star without drawing the view again: the button would lose the
 * keyboard focus, and among the saved events the card would vanish under the finger. It
 * goes with the next redraw.
 *
 * @param {HTMLElement} star Button with data-star, on a card or in the detail view.
 */
export function toggleStar(star) {
  const id = /** @type {string} */ (star.dataset.star);
  if (saved.toggle(id)) requestPersistence();
  syncSavedCount();
  // The stored list was read again: it may have changed other stars too.
  syncStars();
}

/** Brings every star on the page up to date with the saved list. */
export function syncStars() {
  for (const star of /** @type {NodeListOf<HTMLElement>} */ (document.querySelectorAll("[data-star]"))) showStar(star);
}

/** @param {HTMLElement} star */
function showStar(star) {
  const id = /** @type {string} */ (star.dataset.star);
  const isSaved = saved.has(id);
  const action = isSaved ? t("event.unsave") : t("event.save");
  // Many cards have a star, so there the name says which event it is.
  const ev = star.classList.contains("card-star") ? state.byId.get(id) : undefined;
  setPressed(star, isSaved);
  star.setAttribute("aria-label", ev ? `${action}: ${ev.title}` : action);
  star.title = action;
}
