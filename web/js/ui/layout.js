/* openLitfass – columns, sticky offsets and scrolling of the list */
import { minutesOfDay } from "../lib/dates.js";
import { columnLayout, isWeek } from "../lib/week.js";
import { el, instanceNow, state } from "../state.js";
import { settleNavigation } from "./navigation.js";

const columnsFit = window.matchMedia("(width >= 80rem)");
const COLUMN_GAP = 12; // --space-3
const PAGE_PADDING = 16; // --space-4
let shownDays = 0;

/** @returns {boolean} Whether the window has room for days next to each other. */
export function hasColumns() { return columnsFit.matches; }

/** @param {number} [days] Days next to each other, 0 for a list; without it as before. */
export function updateColumns(days = shownDays) {
  shownDays = days;
  el.groups.classList.toggle("is-columns", days > 0);
  el.groups.classList.toggle("is-week", isWeek(days));
  if (!days) return;
  const root = document.documentElement;
  const { columns, width } = columnLayout(days, {
    page: root.clientWidth - 2 * PAGE_PADDING,
    content: el.viewList.clientWidth,
    gap: COLUMN_GAP,
    rem: Number.parseFloat(getComputedStyle(root).fontSize)
  });
  el.groups.style.setProperty("--cols", String(columns));
  el.groups.style.setProperty("--cols-width", `${width}px`);
}

// The CSS decides by the size of the window what stays at the top.
/** @param {HTMLElement} bar */
export const stuckHeight = (bar) => (getComputedStyle(bar).position === "sticky" ? bar.offsetHeight : 0);

// The strip of running events lies over the list below the toolbar.
const stuckStrip = () => (stuckHeight(el.toolbar) ? el.longStrip.offsetHeight : 0);

/** @returns {number} Height of the bars that stay at the top while scrolling. */
export function coveredHeight() { return stuckHeight(el.header) + stuckHeight(el.toolbar) + stuckStrip(); }

/** Passes the real heights of the bars at the top to the CSS. */
export function measureSticky() {
  const root = document.documentElement.style;
  // Whether the header stays at the top is up to the CSS, which knows it for a
  // new width before this function runs again.
  const header = stuckHeight(el.header);
  if (header) root.setProperty("--header-stuck", `${header}px`);
  else root.removeProperty("--header-stuck");
  root.setProperty("--tb", `${stuckHeight(el.toolbar)}px`);
  root.setProperty("--strip-h", `${stuckStrip()}px`);
}

// A date bar that is one line (ui/date-bar.js) stays so through a scroll of the
// app, a step to another day among them: above this position it would be full.
function lineTop() {
  if (el.toolbar.hidden || !el.toolbar.classList.contains("is-collapsed")) return 0;
  return el.header.offsetTop + el.header.offsetHeight + Number.parseFloat(el.toolbar.style.marginBottom);
}

/**
 * Scrolls to the first event that starts now or later. What has started today
 * (running and all-day events, too) is above it; when nothing starts any more
 * today, it is the first event of a later day. The strip of running events is
 * part of the toolbar, so the target stands below it. A week starts at the top:
 * its days begin next to each other.
 */
export function scrollToNow() {
  if (isWeek(shownDays)) { scrollToTop(); return; }
  const cards = [.../** @type {NodeListOf<HTMLElement>} */ (el.groups.querySelectorAll(".event-card"))];
  const current = minutesOfDay(instanceNow());
  const target = cards.find((card) => !("start" in card.dataset) || Number(card.dataset.start) >= current);
  // Sorted by distance the cards are not in the order of time.
  const isByDistance = state.near.sort && state.near.origin;
  if (isByDistance || !target || target === cards[0]) { scrollToTop(); return; }
  measureSticky();
  const item = /** @type {HTMLElement} */ (target.closest("li"));
  const group = /** @type {HTMLElement} */ (target.closest(".day-group"));
  const isFirst = group.querySelector("li") === item;
  const heading = isFirst ? 0 : stuckHeight(/** @type {HTMLElement} */ (group.querySelector(".day-heading")));
  const top = (isFirst ? group : item).getBoundingClientRect().top + window.scrollY - coveredHeight() - heading - (stuckStrip() ? 0 : 8); // the strip has its own gap
  window.scrollTo({ top: Math.max(lineTop(), top) });
  settleNavigation();
}

/** Scrolls to the top of the page. */
export function scrollToTop() {
  window.scrollTo({ top: lineTop() });
  settleNavigation();
}
