/* openLitfass – list of events, also used for "Gemerkt"
   The buttons in the result line and in the empty state are bound in
   filters.js. */
import { t } from "../i18n.js";
import { iso, longRunning } from "../lib/dates.js";
import { dayHeading, longDate } from "../lib/format.js";
import { escapeHtml } from "../lib/html.js";
import { currentRange, el, hasActiveFilters, instanceNow, nextEventAfterRange, shownEvents, state, todayISO } from "../state.js";
import { cardHtml, longStripHtml, updateCardStatus, updateLongStrip } from "../ui/cards.js";
import { focusKey, restoreFocus } from "../ui/focus.js";
import { updateColumns } from "../ui/layout.js";

// What the list shows since the last renderList, for refreshList.
const drawn = { today: "", events: [], head: "", count: "" };

const isSavedView = () => state.view === "saved";

function linkButton(id, label) { return `<button type="button" class="link-btn" id="${id}">${label}</button>`; }

function countText(events) {
  const cancelled = events.filter((ev) => ev.cancelled).length;
  return [
    isSavedView() ? t("list.savedHeading") : "",
    t("list.eventCount", { count: events.length }),
    cancelled ? t("list.cancelledCount", { count: cancelled }) : ""
  ].filter(Boolean).join(" · ");
}

function renderResultCount(events, noCoords) {
  const isLater = !isSavedView() && !state.search && currentRange().from > todayISO();
  const hasCount = events.length > 0 || isLater;
  const parts = [];
  if (hasCount || !noCoords) parts.push(escapeHtml(countText(events)));
  if (isLater) parts.push(linkButton("backToToday", t("period.backToToday")));
  if (noCoords) parts.push(escapeHtml(t("near.hidden", { count: noCoords })), linkButton("nearOff", t("near.off")));
  // Screen readers read the count again whenever it is written.
  const html = parts.join(" · ");
  if (html !== drawn.count) el.resultCount.innerHTML = html;
  drawn.count = html;
  el.resultCount.hidden = !hasCount && !noCoords;
}

// Heading of a day, for today with the strip of the long events.
function headHtml(day, events, now) {
  const heading = `<h2 class="day-heading">${escapeHtml(dayHeading(day, now))}</h2>`;
  const long = day === iso(now) ? longRunning(events, now) : [];
  return long.length ? `<div class="day-sticky">${heading}${longStripHtml(long)}</div>` : heading;
}

function dayHtml(day, events, now) {
  const today = iso(now);
  return `<section class="day-group"${day === today ? " data-today" : ""} aria-label="${escapeHtml(longDate(day))}">` +
    headHtml(day, events, now) +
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
  drawn.today = iso(now);
  drawn.events = days.get(drawn.today) || [];
  drawn.head = headHtml(drawn.today, drawn.events, now);
  el.listHeading.textContent = isSavedView() ? t("list.savedHeading") : t("list.heading");
  renderResultCount(events, noCoords);
  el.groups.innerHTML = [...days].map(([day, ofDay]) => dayHtml(day, ofDay, now)).join("");
  updateColumns(days.size || 1);
  updateLongStrip();
  renderEmpty(events.length === 0);
}

// Runs a change of the list; the focused control keeps the focus and its
// place on the screen, if it is still there afterwards.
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
  group.querySelectorAll(".event-card").forEach((card, i) => { updateCardStatus(card, drawn.events[i], now); });
  const head = headHtml(drawn.today, drawn.events, now);
  if (head === drawn.head) return;
  drawn.head = head;
  keepFocus(() => {
    group.firstElementChild.outerHTML = head;
    updateLongStrip();
  });
}
