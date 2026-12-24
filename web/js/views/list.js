/* openLitfass – list of events, also used for "Gemerkt"
   The buttons in the result line and in the empty state are bound in
   filters.js. */
import { t } from "../i18n.js";
import { iso, longRunning } from "../lib/dates.js";
import { dayHeading, longDate } from "../lib/format.js";
import { html, joinHtml, replaceHtml, setHtml } from "../lib/html.js";
import { currentRange, el, hasActiveFilters, instanceNow, nextEventAfterRange, shownEvents, state, todayISO } from "../state.js";
import { cardHtml, longStripHtml, updateCardStatus, updateLongStrip } from "../ui/cards.js";
import { focusKey, restoreFocus } from "../ui/focus.js";
import { updateColumns } from "../ui/layout.js";

// What the list shows since the last renderList, for refreshList.
const drawn = { today: "", events: /** @type {CalendarEvent[]} */ ([]), head: "", count: "" };

const isSavedView = () => state.view === "saved";

/**
 * @param {string} id
 * @param {string} label
 */
function linkButton(id, label) { return html`<button type="button" class="link-btn" id="${id}">${label}</button>`; }

/** @param {CalendarEvent[]} events */
function countText(events) {
  const cancelled = events.filter((ev) => ev.cancelled).length;
  return [
    isSavedView() ? t("list.savedHeading") : "",
    t("list.eventCount", { count: events.length }),
    cancelled ? t("list.cancelledCount", { count: cancelled }) : ""
  ].filter(Boolean).join(" · ");
}

/**
 * @param {CalendarEvent[]} events
 * @param {number} noCoords
 */
function renderResultCount(events, noCoords) {
  const isLater = !isSavedView() && !state.search && currentRange().from > todayISO();
  const hasCount = events.length > 0 || isLater;
  const parts = [];
  if (hasCount || !noCoords) parts.push(countText(events));
  if (isLater) parts.push(linkButton("backToToday", t("period.backToToday")));
  if (noCoords) parts.push(t("near.hidden", { count: noCoords }), linkButton("nearOff", t("near.off")));
  // Screen readers read the count again whenever it is written.
  const line = joinHtml(parts, " · ");
  if (String(line) !== drawn.count) setHtml(el.resultCount, line);
  drawn.count = String(line);
  // Without matches the message below says so: the count stays for screen
  // readers only, as a status that is hidden is not announced.
  el.resultCount.classList.toggle("sr-only", !hasCount && !noCoords);
}

// Heading of a day, for today with the strip of the long events.
/**
 * @param {string} day
 * @param {CalendarEvent[]} events
 * @param {Date} now
 */
function headHtml(day, events, now) {
  const heading = html`<h2 class="day-heading" data-day="${day}">${dayHeading(day, now)}</h2>`;
  const long = day === iso(now) ? longRunning(events, now) : [];
  return long.length ? html`<div class="day-sticky">${heading}${longStripHtml(long)}</div>` : heading;
}

/**
 * @param {string} day
 * @param {CalendarEvent[]} events
 * @param {Date} now
 */
function dayHtml(day, events, now) {
  const today = iso(now);
  return html`<section class="day-group"${day === today ? " data-today" : ""} aria-label="${longDate(day)}">
    ${headHtml(day, events, now)}
    <ul class="event-list">${events.map((ev) => cardHtml(ev, now, today))}</ul></section>`;
}

function emptyMessage() {
  if (isSavedView()) return { title: t("list.emptySaved"), hint: t("list.emptySavedHint") };
  const next = state.search ? undefined : nextEventAfterRange();
  if (next) {
    const day = dayHeading(next.date, instanceNow());
    return { title: t("list.emptyRange"), button: { id: "emptyNext", label: t("list.nextEvent", { day }) } };
  }
  if (hasActiveFilters()) return { title: t("list.emptyFiltered"), button: { id: "emptyReset", label: t("filter.reset") } };
  return { title: t("list.emptyNoData"), hint: t("list.emptyNoDataHint") };
}

/** @param {boolean} isEmpty */
function renderEmpty(isEmpty) {
  el.empty.hidden = !isEmpty;
  if (!isEmpty) return;
  const { title, hint, button } = emptyMessage();
  setHtml(el.empty, html`<strong>${title}</strong>${hint ? html`<span>${hint}</span>` : ""}${
    button ? html`<br><button type="button" class="btn" id="${button.id}">${button.label}</button>` : ""}`);
}

/** Draws the list for the current filters, grouped by day. */
export function renderList() {
  const { events, noCoords } = shownEvents();
  const days = new Map();
  for (const ev of events) {
    if (!days.has(ev.date)) days.set(ev.date, []);
    days.get(ev.date).push(ev);
  }
  const now = instanceNow();
  drawn.today = iso(now);
  drawn.events = days.get(drawn.today) || [];
  drawn.head = String(headHtml(drawn.today, drawn.events, now));
  el.listHeading.textContent = isSavedView() ? t("list.savedHeading") : t("list.heading");
  renderResultCount(events, noCoords);
  setHtml(el.groups, html`${[...days].map(([day, ofDay]) => dayHtml(day, ofDay, now))}`);
  updateColumns(days.size || 1);
  updateLongStrip();
  renderEmpty(events.length === 0);
}

/**
 * @returns {HTMLElement} Where to go on in a list drawn for other days or
 *   filters: the heading of the day at the top of the screen; without events
 *   the message, otherwise the heading of the view.
 */
export function listStart() {
  if (!el.empty.hidden) return el.empty;
  const covered = el.header.offsetHeight + (el.toolbar.hidden ? 0 : el.toolbar.offsetHeight);
  const groups = /** @type {NodeListOf<HTMLElement>} */ (el.groups.querySelectorAll(".day-group"));
  const group = [...groups].find((day) => day.getBoundingClientRect().bottom > covered);
  return group?.querySelector("h2") ?? el.listHeading;
}

// Runs a change of the list; the focused control keeps the focus and its
// place on the screen, if it is still there afterwards.
/** @param {() => void} change */
function keepFocus(change) {
  const key = focusKey(el.groups);
  change();
  if (key) restoreFocus(el.groups, key);
}

/**
 * Brings the time status of the list up to date. Only the cards and the strip
 * of today change with the time; everything is drawn again only on a new day.
 */
export function refreshList() {
  const now = instanceNow();
  if (iso(now) !== drawn.today) { keepFocus(renderList); return; }
  const group = el.groups.querySelector("[data-today]");
  if (!group) return;
  /** @type {NodeListOf<HTMLElement>} */ (group.querySelectorAll(".event-card")).forEach((card, i) => { updateCardStatus(card, drawn.events[i], now); });
  const head = headHtml(drawn.today, drawn.events, now);
  if (String(head) === drawn.head) return;
  drawn.head = String(head);
  keepFocus(() => {
    replaceHtml(/** @type {Element} */ (group.firstElementChild), head);
    updateLongStrip();
  });
}

/** Draws the list again after a change from outside; the focused control keeps the focus. */
export function redrawList() { keepFocus(renderList); }
