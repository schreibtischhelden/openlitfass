/* openLitfass – columns, sticky offsets and scrolling of the list */
import { minutesOfDay } from "../lib/dates.js";
import { el, instanceNow, state } from "../state.js";
import { settleNavigation } from "./navigation.js";

// Several days next to each other from 80rem on, as many as fit with COLUMN_MIN
// px each and at most as many as there are days. More days go into the next
// row. The columns get wider than the rest of the page (up to WIDE_MAX): to
// both sides, or next to the sidebar only to the right.
const columnsFit = window.matchMedia("(width >= 80rem)");
const COLUMN_MIN = 260;
const COLUMN_GAP = 16;
const WIDE_MAX = 1960;
let shownDays = 1;

/** @param {number} [days] Days in the list; without it as before. */
export function updateColumns(days = shownDays) {
  shownDays = days;
  const pageWidth = document.documentElement.clientWidth;
  const widest = Math.min(pageWidth, WIDE_MAX) - 2 * COLUMN_GAP;
  // Not of the view: that moves while it slides.
  const listLeft = el.main.getBoundingClientRect().left + Number.parseFloat(getComputedStyle(el.main).paddingLeft);
  const hasSidebar = el.filterSidebar.getClientRects().length > 0;
  const start = hasSidebar ? listLeft : (pageWidth - widest) / 2;
  const available = Math.min(widest, pageWidth - COLUMN_GAP - start);
  const fitting = columnsFit.matches ? Math.floor((available + COLUMN_GAP) / (COLUMN_MIN + COLUMN_GAP)) : 1;
  const columns = Math.max(1, Math.min(days, fitting));
  el.groups.classList.toggle("is-columns", columns > 1);
  el.groups.style.setProperty("--cols", String(columns));
  el.groups.style.setProperty("--cols-start", `${start - listLeft}px`);
  el.groups.style.setProperty("--cols-width", `${available}px`);
}

// The CSS decides by the size of the window what stays at the top.
/** @param {HTMLElement} bar */
const stuckHeight = (bar) => (getComputedStyle(bar).position === "sticky" ? bar.offsetHeight : 0);

/** @returns {number} Height of the bars that stay at the top while scrolling. */
export function coveredHeight() { return stuckHeight(el.header) + stuckHeight(el.toolbar); }

/** Passes the real heights of the bars at the top to the CSS. */
export function measureSticky() {
  const root = document.documentElement.style;
  root.setProperty("--hdr", `${stuckHeight(el.header)}px`);
  root.setProperty("--tb", `${stuckHeight(el.toolbar)}px`);
}

/**
 * Scrolls to the first event that starts now or later. What has started today
 * (running and all-day events, too) is above it; when nothing starts any more
 * today, it is the first event of a later day.
 */
export function scrollToNow() {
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
  const top = (isFirst ? group : item).getBoundingClientRect().top + window.scrollY - coveredHeight() - heading - 8;
  window.scrollTo({ top: Math.max(0, top) });
  settleNavigation();
}

/** Scrolls to the top of the page. */
export function scrollToTop() {
  window.scrollTo({ top: 0 });
  settleNavigation();
}
