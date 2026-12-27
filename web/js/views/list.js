/* openLitfass – list of events, also used for the saved ones
   The buttons in the result line and in the message without events are bound
   in filters.js. */
import { periodAddress } from "../address.js";
import { t } from "../i18n.js";
import { iso, runningStrip } from "../lib/dates.js";
import { dayHeading, longDate, rangeText } from "../lib/format.js";
import { html, joinHtml, setHtml } from "../lib/html.js";
import { daysOf, excerpt, isWeek, MAX_COLUMNS } from "../lib/week.js";
import { currentRange, el, instanceNow, shownEvents, state, todayISO } from "../state.js";
import { cardHtml, stripHtml, updateCardStatus } from "../ui/cards.js";
import { foldSidebar, showCount } from "../ui/filter-sheet.js";
import { focusKey, restoreFocus } from "../ui/focus.js";
import { coveredHeight, hasColumns, updateColumns } from "../ui/layout.js";
import { inContent } from "../ui/markup.js";
import { messageHtml } from "../ui/message.js";
import { emptyListMessage } from "./empty-list.js";

/** @typedef {import("../ui/message.js").Message} Message */

// What the list shows since the last renderList, for refreshList.
const drawn = { today: "", events: /** @type {CalendarEvent[]} */ ([]), count: "", columns: 0, strip: "" };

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
 * @param {Message | null} message Shown instead of events.
 */
function renderResultCount(events, noCoords, message) {
  const isSearch = isSearching();
  const isLater = !isSavedView() && !isSearch && currentRange().from > todayISO();
  const cancelled = events.filter((ev) => ev.cancelled).length;
  const count = t("list.eventCount", { count: events.length });
  const parts = [];
  // For screen readers only: the count of a search, which its heading shows, and
  // the title of the message, as a status that is hidden is not announced.
  const spoken = message?.title ?? (isSearch ? count : "");
  if (!isSearch && !message) parts.push(count);
  if (cancelled) parts.push(t("list.cancelledCount", { count: cancelled }));
  if (isSearch) parts.push(t("search.allDays"));
  // The message may offer the same way back.
  if (isLater && message?.action?.id !== "emptyToday") parts.push(linkButton("backToToday", t("period.backToToday")));
  if (noCoords) parts.push(t("near.hidden", { count: noCoords }), linkButton("nearOff", t("near.off")));
  // Screen readers read the count again whenever it is written.
  const line = html`${spoken ? html`<span class="sr-only">${spoken}${parts.length ? " · " : ""}</span>` : ""}${joinHtml(parts, " · ")}`;
  if (String(line) !== drawn.count) setHtml(el.resultCount, line);
  drawn.count = String(line);
  // No empty line above the message.
  el.resultCount.classList.toggle("sr-only", !parts.length);
}

// The days that stand next to each other, also those without events; none for
// a list: in a narrow window, for a long period, for the saved events and in a search.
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
  return html`<a class="day-more" href="${periodAddress("day", day, 1)}">${t("list.moreOfDay", { count })}<span class="sr-only"> – ${longDate(day)}</span></a>`;
}

/**
 * @param {CalendarEvent[]} events Events of today.
 * @param {Date} now
 * @returns {{ at: number, html: import("../lib/html.js").Html | null }} html
 *   is null without a strip: sorted by distance the list is not in the order of
 *   time, and it opens at the top, as a week does, with every card in sight.
 */
function stripOf(events, now) {
  const opensAtTop = (state.near.sort && state.near.origin) || isWeek(drawn.columns);
  const { at, events: running } = runningStrip(events, now);
  return { at, html: running.length && !opensAtTop ? stripHtml(running) : null };
}

// The list compares it to see whether the strip has changed.
/** @param {{ at: number, html: unknown }} strip */
const stripKey = (strip) => (strip.html ? `${strip.at} ${strip.html}` : "");

/**
 * @param {string} day
 * @param {CalendarEvent[]} events
 * @param {Date} now
 * @param {number} [hidden] Further events of the day.
 */
function dayHtml(day, events, now, hidden = 0) {
  const today = iso(now);
  const cards = events.map((ev) => cardHtml(ev, now, today));
  const strip = day === today ? stripOf(events, now) : null;
  if (strip?.html) cards.splice(strip.at, 0, html`<li class="long-strip-item">${strip.html}</li>`);
  const list = events.length ? html`<ul class="event-list">${cards}</ul>`
    : html`<p class="day-empty">${t("list.emptyDay")}</p>`;
  return html`<section class="day-group"${day === today ? " data-today" : ""} aria-label="${longDate(day)}">
    <h2 class="day-heading" data-day="${day}">${dayHeading(day, now)}</h2>
    ${list}${moreHtml(day, hidden)}</section>`;
}

/** @returns {string} Name of the list for the title of the page, "" for a day: that is the start page. */
export function periodLabel() {
  if (state.period === "weekend") return t("period.weekend");
  return state.period === "period" ? t("period.label") : "";
}

/** @param {Message | null} message */
function renderMessage(message) {
  el.empty.hidden = !message;
  if (message) setHtml(el.empty, messageHtml(message));
}

/**
 * Shows a message before there is a list: while the events are loading, or when
 * that failed. Above the prerendered events, which may be many.
 *
 * @param {Message} message
 */
export function showStartMessage(message) {
  el.groups.before(el.empty);
  renderMessage(message);
  renderResultCount([], 0, message);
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

// The saved events and a search show their heading. The list has its period in the
// date bar: there the heading, which names it, is for screen readers and the
// outline only.
/** @param {number} count */
function renderHeading(count) {
  if (isSearching()) setHtml(el.listHeading, searchHeading(count));
  else if (isSavedView()) el.listHeading.textContent = t("list.savedHeading");
  else el.listHeading.textContent = t("list.headingPeriod", { period: rangeText(state.period, currentRange()) });
  el.listHeading.classList.toggle("sr-only", !isSavedView() && !isSearching());
  // Of the saved events all are shown, whatever the filters.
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
  drawn.strip = stripKey(stripOf(drawn.events, now));
  const message = events.length ? null : emptyListMessage();
  renderHeading(events.length);
  renderResultCount(events, noCoords, message);
  showCount(events.length);
  foldSidebar(isWeek(columns.length));
  setHtml(el.groups, html`${days.map((day) => {
    const shown = shownOf(day);
    return dayHtml(day, shown, now, (byDay.get(day)?.length ?? 0) - shown.length);
  })}`);
  updateColumns(columns.length);
  renderMessage(message);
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
 * Brings the time status of the list up to date. Only the cards and the strip
 * of today change with the time; everything is drawn again only on a new day, or
 * when the window got room for columns or lost it.
 */
export function refreshList() {
  const now = instanceNow();
  if (iso(now) !== drawn.today || columnDays().length !== drawn.columns) { keepFocus(renderList); return; }
  const group = el.groups.querySelector("[data-today]");
  if (!group) return;
  /** @type {NodeListOf<HTMLElement>} */ (group.querySelectorAll(".event-card")).forEach((card, i) => { updateCardStatus(card, drawn.events[i], now); });
  updateStrip(group, now);
}

// Takes the strip to where the list would open now, with what runs now.
/**
 * @param {Element} group Day of today.
 * @param {Date} now
 */
function updateStrip(group, now) {
  const strip = stripOf(drawn.events, now);
  const key = stripKey(strip);
  if (key === drawn.strip) return;
  drawn.strip = key;
  const list = group.querySelector(".event-list");
  if (!list) return;
  keepFocus(() => {
    list.querySelector(".long-strip-item")?.remove();
    if (!strip.html) return;
    const item = document.createElement("li");
    item.className = "long-strip-item";
    setHtml(item, strip.html);
    list.insertBefore(item, list.querySelectorAll(".event-item")[strip.at] ?? null);
  });
}

/** Draws the list again after a change from outside; the focused control keeps the focus. */
export function redrawList() { keepFocus(renderList); }
