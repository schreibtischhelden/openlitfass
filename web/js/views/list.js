/* openLitfass – list of events, also used for "Gemerkt"
   The buttons in the result line and in the empty state are bound in
   filters.js. */
import { t } from "../i18n.js";
import { iso } from "../lib/dates.js";
import { dayHeading, longDate, rangeText } from "../lib/format.js";
import { html, joinHtml, setHtml } from "../lib/html.js";
import { periodHash } from "../lib/route.js";
import { daysOf, excerpt, isWeek, MAX_COLUMNS } from "../lib/week.js";
import { currentRange, el, hasActiveFilters, instanceNow, nextEventAfterRange, shownEvents, state, todayISO } from "../state.js";
import { cardHtml, updateCardStatus } from "../ui/cards.js";
import { foldSidebar, showCount } from "../ui/filter-sheet.js";
import { focusKey, restoreFocus } from "../ui/focus.js";
import { coveredHeight, hasColumns, updateColumns } from "../ui/layout.js";
import { inContent } from "../ui/markup.js";

// What the list shows since the last renderList, for refreshList.
const drawn = { today: "", events: /** @type {CalendarEvent[]} */ ([]), count: "", columns: 0 };

const isSavedView = () => state.view === "saved";
const isSearching = () => Boolean(state.search) && !isSavedView();

/**
 * @param {string} id
 * @param {string} label
 */
function linkButton(id, label) { return html`<button type="button" class="link-btn" id="${id}">${label}</button>`; }

/**
 * @param {CalendarEvent[]} events
 * @param {number} noCoords
 */
function renderResultCount(events, noCoords) {
  const isSearch = isSearching();
  const isLater = !isSavedView() && !isSearch && currentRange().from > todayISO();
  const cancelled = events.filter((ev) => ev.cancelled).length;
  const hasCount = events.length > 0 || isLater;
  const count = t("list.eventCount", { count: events.length });
  const parts = [];
  // The heading of a search shows the count: here it is for screen readers only.
  if (!isSearch && (hasCount || !noCoords)) parts.push(count);
  if (cancelled) parts.push(t("list.cancelledCount", { count: cancelled }));
  if (isSearch) parts.push(t("search.allDays"));
  if (isLater) parts.push(linkButton("backToToday", t("period.backToToday")));
  if (noCoords) parts.push(t("near.hidden", { count: noCoords }), linkButton("nearOff", t("near.off")));
  // Screen readers read the count again whenever it is written.
  const line = html`${isSearch ? html`<span class="sr-only">${count} · </span>` : ""}${joinHtml(parts, " · ")}`;
  if (String(line) !== drawn.count) setHtml(el.resultCount, line);
  drawn.count = String(line);
  // Without matches the message below says so: the count stays for screen
  // readers only, as a status that is hidden is not announced. A search says
  // which days it covers, all the more without matches.
  el.resultCount.classList.toggle("sr-only", !hasCount && !noCoords && !isSearch);
}

// The days that stand next to each other, also those without events; none for
// a list: in a narrow window, for a long period, in "Gemerkt" and in a search.
/** @returns {string[]} */
function columnDays() {
  if (!hasColumns() || state.view !== "list" || state.search) return [];
  const { start, from, to } = currentRange();
  if (start === to || daysOf(start, to).length > MAX_COLUMNS) return [];
  return daysOf(from, to);
}

// A link, so that "back" leads to the week again.
/**
 * @param {string} day
 * @param {number} count Events that are not shown.
 */
function moreHtml(day, count) {
  if (!count) return "";
  return html`<a class="day-more" href="#${periodHash("tag", day, 1)}">${t("list.moreOfDay", { count })}<span class="sr-only"> – ${longDate(day)}</span></a>`;
}

/**
 * @param {string} day
 * @param {CalendarEvent[]} events
 * @param {Date} now
 * @param {number} [hidden] Further events of the day.
 */
function dayHtml(day, events, now, hidden = 0) {
  const today = iso(now);
  const list = events.length ? html`<ul class="event-list">${events.map((ev) => cardHtml(ev, now, today))}</ul>`
    : html`<p class="day-empty">${t("list.emptyDay")}</p>`;
  return html`<section class="day-group"${day === today ? " data-today" : ""} aria-label="${longDate(day)}">
    <h2 class="day-heading" data-day="${day}">${dayHeading(day, now)}</h2>
    ${list}${moreHtml(day, hidden)}</section>`;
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

// What was searched and the number of hits. A picked title or location is
// text of the instance.
/** @param {number} count */
function searchHeading(count) {
  const { search, searchField } = state;
  if (!searchField) return html`${t("search.hits", { count, query: search })}`;
  // Without a value the placeholder stays and shows where the name goes.
  const text = searchField === "title" ? t("search.hitsTitle", { count }) : t("search.hitsLocation", { count });
  const [before, after] = text.split("{query}");
  return html`${before}${inContent(search)}${after}`;
}

// "Gemerkt" and a search show their heading. The list has its period in the
// date bar: there the heading, which names it, is for screen readers and the
// outline only.
/** @param {number} count */
function renderHeading(count) {
  if (isSearching()) setHtml(el.listHeading, searchHeading(count));
  else if (isSavedView()) el.listHeading.textContent = t("list.savedHeading");
  else el.listHeading.textContent = t("list.headingPeriod", { period: rangeText(state.period, currentRange()) });
  el.listHeading.classList.toggle("sr-only", !isSavedView() && !isSearching());
  // "Gemerkt" shows all saved events, whatever the filters.
  el.activeFilters.hidden = isSavedView();
}

/**
 * @param {CalendarEvent[]} events
 * @returns {Map<string, CalendarEvent[]>}
 */
function groupByDay(events) {
  const days = new Map();
  for (const ev of events) {
    if (!days.has(ev.date)) days.set(ev.date, []);
    days.get(ev.date).push(ev);
  }
  return days;
}

/** Draws the list for the current filters, grouped by day. */
export function renderList() {
  const { events, noCoords } = shownEvents();
  const byDay = groupByDay(events);
  const columns = columnDays();
  // Without any event the message below stands for all days.
  const days = events.length && columns.length ? columns : [...byDay.keys()];
  const now = instanceNow();
  const shownOf = (/** @type {string} */ day) => {
    const ofDay = byDay.get(day) ?? [];
    return isWeek(columns.length) ? excerpt(ofDay, now) : ofDay;
  };
  drawn.today = iso(now);
  drawn.events = shownOf(drawn.today);
  drawn.columns = columns.length;
  renderHeading(events.length);
  renderResultCount(events, noCoords);
  showCount(events.length);
  foldSidebar(isWeek(columns.length));
  setHtml(el.groups, html`${days.map((day) => {
    const shown = shownOf(day);
    return dayHtml(day, shown, now, (byDay.get(day)?.length ?? 0) - shown.length);
  })}`);
  updateColumns(columns.length);
  renderEmpty(events.length === 0);
}

/**
 * @returns {HTMLElement} Where to go on in a list drawn for other days or
 *   filters: the heading of the day at the top of the screen; without events
 *   the message, otherwise the heading of the view.
 */
export function listStart() {
  if (!el.empty.hidden) return el.empty;
  const covered = coveredHeight();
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
 * Brings the time status of the list up to date. Only the cards of
 * today change with the time; everything is drawn again only on a new day, or
 * when the window got room for columns or lost it.
 */
export function refreshList() {
  const now = instanceNow();
  if (iso(now) !== drawn.today || columnDays().length !== drawn.columns) { keepFocus(renderList); return; }
  const group = el.groups.querySelector("[data-today]");
  if (!group) return;
  /** @type {NodeListOf<HTMLElement>} */ (group.querySelectorAll(".event-card")).forEach((card, i) => { updateCardStatus(card, drawn.events[i], now); });
}

/** Draws the list again after a change from outside; the focused control keeps the focus. */
export function redrawList() { keepFocus(renderList); }
