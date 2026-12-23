/* openLitfass – event cards, their star and the strip of long events */
import { t } from "../i18n.js";
import { ICON, svg } from "../icons.js";
import { minutes, timeState } from "../lib/dates.js";
import { ATTRIBUTES } from "../lib/filter.js";
import { distanceText, priceText } from "../lib/format.js";
import { escapeHtml } from "../lib/html.js";
import { requestPersistence } from "../lib/saved-list.js";
import { distanceTo, el, saved, state } from "../state.js";
import { setPressed } from "./markup.js";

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
 * @param {string | undefined} category
 * @returns {string}
 */
export function categoryLabel(category) {
  if (!category) return "";
  return `<span class="category-label">${svg(state.categoryIcons.get(category) || ICON.fallback)}${escapeHtml(category)}</span>`;
}

/**
 * @param {string} type
 * @returns {string}
 */
export function placeTypeLabel(type) {
  return `<span class="category-label">${svg(state.placeTypeIcons.get(type) || ICON.pin)}${escapeHtml(type)}</span>`;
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
  if (ev.location?.name) meta.push(`<span>${svg(ICON.pin)} ${escapeHtml(ev.location.name)}</span>`);
  const distance = distanceText(distanceTo(ev));
  if (distance) meta.push(`<span class="event-distance"><span class="sr-only">${t("distance.label")}: </span>${escapeHtml(distance)}</span>`);
  const price = priceText(ev.price);
  if (price) meta.push(`<span>${escapeHtml(price)}</span>`);
  return meta.join("") + ATTRS.filter((a) => a.key !== "free" && ATTRIBUTES[a.key](ev))
    .map((a) => `<span title="${escapeHtml(a.label)}" aria-label="${escapeHtml(a.label)}">${svg(a.icon)}</span>`).join("");
}

// Cancelled events stay in the list, so that people who meant to go learn of
// it. The badge is text, not only a colour. Cancelled wins over the time
// status, sold out only counts while the event takes place.
/**
 * @param {CalendarEvent} ev
 * @param {ReturnType<typeof timeState>} status
 */
function badgesHtml(ev, status) {
  const badge = ev.cancelled ? `<span class="cancelled-badge">${cancelLabel(ev)}</span>`
    : ev.soldOut ? `<span class="soldout-badge">${t("event.soldOut")}</span>` : "";
  if (status === "running") return `<span class="running-badge">${t("event.running")}</span>${badge}`;
  if (status === "ended") return `<span class="sr-only">${t("event.ended")}: </span>${badge}`;
  return badge;
}

/** @param {CalendarEvent} ev */
function timeHtml(ev) {
  if (!ev.startTime) return `<small>${t("time.allDay")}</small>`;
  return `${escapeHtml(ev.startTime)}${ev.endTime ? `<small>– ${escapeHtml(ev.endTime)}</small>` : ""}`;
}

/**
 * Card of an event with its star next to (not inside) the link.
 *
 * @param {CalendarEvent} ev
 * @param {Date} now Read once for all cards: instanceNow is slow.
 * @param {string} today
 * @returns {string}
 */
export function cardHtml(ev, now, today) {
  const status = ev.cancelled ? "" : timeState(ev, now);
  const start = ev.date === today ? ` data-start="${minutes(ev.startTime) ?? -1}"` : ""; // for scrollToNow
  const isSaved = saved.has(ev.id);
  const action = isSaved ? t("event.unsave") : t("event.save");
  return `<li class="event-item"><a class="event-card${ev.cancelled ? " event-card--cancelled" : ""}${status ? ` event-card--${status}` : ""}"${start} href="#${encodeURIComponent(ev.id)}">` +
    `<div class="event-card__time">${timeHtml(ev)}</div>` +
    `<div class="event-card__body">${badgesHtml(ev, status)}${categoryLabel(ev.category)}` +
    `<h3 class="event-card__title">${escapeHtml(ev.title)}</h3>` +
    `<p class="event-card__meta">${metaHtml(ev)}</p></div></a>` +
    `<button type="button" class="card-star${isSaved ? " is-active" : ""}" data-star="${escapeHtml(ev.id)}" ` +
    `aria-pressed="${isSaved}" aria-label="${action}: ${escapeHtml(ev.title)}" ` +
    `title="${action}">${svg(ICON.star)}</button></li>`;
}

/** Shows how many events are saved. */
export function syncSavedCount() {
  const n = saved.count((id) => state.byId.has(id));
  el.savedCount.hidden = n === 0;
  el.savedCount.textContent = String(n);
}

/** @param {string} id */
export function toggleSaved(id) {
  if (saved.toggle(id)) requestPersistence();
  syncSavedCount();
}

/**
 * Switches the star of a card without drawing the list again: in "Gemerkt"
 * the card would vanish under the finger. It goes with the next redraw.
 *
 * @param {HTMLElement} star
 */
export function toggleStar(star) {
  const id = /** @type {string} */ (star.dataset.star);
  toggleSaved(id);
  const isSaved = saved.has(id);
  const action = isSaved ? t("event.unsave") : t("event.save");
  const ev = state.byId.get(id);
  setPressed(star, isSaved);
  star.setAttribute("aria-label", ev ? `${action}: ${ev.title}` : action);
  star.title = action;
}

/**
 * Strip with the events that run longer than the next one, see longRunning.
 *
 * @param {CalendarEvent[]} events
 * @returns {string}
 */
export function longStripHtml(events) {
  const items = events.map((ev) => {
    const time = !ev.startTime ? t("time.allDay") : ev.endTime ? `${ev.startTime}–${ev.endTime}` : ev.startTime;
    const href = `#${encodeURIComponent(ev.id)}`;
    return `<li hidden data-card="${href}"><a class="long-strip__item" href="${href}">` +
      `<span class="long-strip__time">${escapeHtml(time)}</span>` +
      `<span class="long-strip__title">${escapeHtml(ev.title)}</span></a></li>`;
  });
  return `<ul class="long-strip" aria-label="${t("list.longRunning")}">${items.join("")}</ul>`;
}

/**
 * Shows an entry of the strip once its card has scrolled under its place in
 * the strip (#50). Cards and entries have the same order, so the visible
 * entries are always the first ones; that is why the places are measured
 * with the whole strip open.
 */
export function updateLongStrip() {
  for (const strip of el.groups.querySelectorAll(".day-sticky .long-strip")) {
    const group = /** @type {Element} */ (strip.closest(".day-group"));
    const items = [...strip.querySelectorAll("li")];
    for (const li of items) li.hidden = false;
    const slots = items.map((li) => li.getBoundingClientRect().bottom);
    items.forEach((li, i) => {
      const card = group.querySelector(`.event-card[href="${li.dataset.card}"]`);
      li.hidden = !card || card.getBoundingClientRect().bottom > slots[i];
    });
  }
}
