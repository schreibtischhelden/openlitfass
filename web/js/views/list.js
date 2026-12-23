/* openLitfass – list of events, also used for "Gemerkt"
   The buttons in the result line and in the empty state are bound in
   filters.js. */
import { t } from "../i18n.js";
import { iso, longRunning } from "../lib/dates.js";
import { dayHeading, longDate } from "../lib/format.js";
import { escapeHtml } from "../lib/html.js";
import { currentRange, el, hasActiveFilters, instanceNow, nextEventAfterRange, shownEvents, state, todayISO } from "../state.js";
import { cardHtml, longStripHtml, updateLongStrip } from "../ui/cards.js";
import { updateColumns } from "../ui/layout.js";

const isSavedView = () => state.view === "saved";

/**
 * @param {string} id
 * @param {string} label
 */
function linkButton(id, label) { return `<button type="button" class="link-btn" id="${id}">${label}</button>`; }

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
  if (hasCount || !noCoords) parts.push(escapeHtml(countText(events)));
  if (isLater) parts.push(linkButton("backToToday", t("period.backToToday")));
  if (noCoords) parts.push(escapeHtml(t("near.hidden", { count: noCoords })), linkButton("nearOff", t("near.off")));
  el.resultCount.innerHTML = parts.join(" · ");
  el.resultCount.hidden = !hasCount && !noCoords;
}

/**
 * @param {string} day
 * @param {CalendarEvent[]} events
 * @param {Date} now
 */
function dayHtml(day, events, now) {
  const today = iso(now);
  const heading = `<h2 class="day-heading">${escapeHtml(dayHeading(day, now))}</h2>`;
  const long = day === today ? longRunning(events, now) : [];
  return `<section class="day-group" aria-label="${escapeHtml(longDate(day))}">` +
    (long.length ? `<div class="day-sticky">${heading}${longStripHtml(long)}</div>` : heading) +
    `<ul class="event-list">${events.map((ev) => cardHtml(ev, now, today)).join("")}</ul></section>`;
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
  el.empty.innerHTML = `<strong>${escapeHtml(title)}</strong>` +
    (hint ? `<span>${escapeHtml(hint)}</span>` : "") +
    (button ? `<br><button type="button" class="btn" id="${button.id}">${escapeHtml(button.label)}</button>` : "");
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
  renderResultCount(events, noCoords);
  el.groups.innerHTML = [...days].map(([day, ofDay]) => dayHtml(day, ofDay, now)).join("");
  updateColumns(days.size || 1);
  updateLongStrip();
  renderEmpty(events.length === 0);
}
