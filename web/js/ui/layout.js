/* openLitfass – columns, sticky offsets and scrolling of the list */
import { minutesOfDay } from "../lib/dates.js";
import { el, instanceNow, state } from "../state.js";
import { updateLongStrip } from "./cards.js";

// Several days next to each other, as many as fit with COLUMN_MIN px each and
// at most as many as there are days. More days go into the next row. With
// columns the page gets wider (up to WIDE_MAX) and the cards compact.
const COLUMN_MIN = 260;
const COLUMN_GAP = 16;
const WIDE_MAX = 1960;
let shownDays = 1;

/** @param {number} [days] Days in the list; without it as before. */
export function updateColumns(days = shownDays) {
  shownDays = days;
  const available = Math.min(document.documentElement.clientWidth, WIDE_MAX) - 2 * COLUMN_GAP;
  const fitting = Math.floor((available + COLUMN_GAP) / (COLUMN_MIN + COLUMN_GAP));
  const columns = Math.max(1, Math.min(days, fitting));
  document.body.classList.toggle("is-wide", columns > 1);
  el.groups.classList.toggle("is-columns", columns > 1);
  el.groups.style.setProperty("--cols", String(columns));
}

const toolbarHeight = () => (el.toolbar.hidden ? 0 : el.toolbar.offsetHeight);

/** Passes the real heights of header and toolbar to the CSS. */
export function measureSticky() {
  const root = document.documentElement.style;
  root.setProperty("--hdr", `${el.header.offsetHeight}px`);
  root.setProperty("--tb", `${toolbarHeight()}px`);
}

// Height of the strip for the entries whose cards end up above the target.
/**
 * @param {Element} group
 * @param {Element} target
 */
function stripHeight(group, target) {
  const strip = /** @type {HTMLElement | null} */ (group.querySelector(".long-strip"));
  if (!strip) return 0;
  for (const item of strip.querySelectorAll("li")) {
    const card = group.querySelector(`.event-card[href="${item.dataset.card}"]`);
    item.hidden = !card || !(card.compareDocumentPosition(target) & Node.DOCUMENT_POSITION_FOLLOWING);
  }
  return strip.offsetHeight;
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
  if (isByDistance || !target || target === cards[0]) { window.scrollTo({ top: 0 }); return; }
  measureSticky();
  const item = /** @type {HTMLElement} */ (target.closest("li"));
  const group = /** @type {HTMLElement} */ (target.closest(".day-group"));
  const isFirst = group.querySelector("li") === item;
  const heading = /** @type {HTMLElement} */ (group.querySelector(".day-sticky") || group.querySelector(".day-heading"));
  // First the strip: it is part of the heading and changes its height.
  const strip = isFirst ? 0 : stripHeight(group, target);
  const covered = isFirst ? 0 : heading.offsetHeight + strip;
  const offset = el.header.offsetHeight + toolbarHeight() + covered + 8;
  const top = (isFirst ? group : item).getBoundingClientRect().top + window.scrollY - offset;
  window.scrollTo({ top: Math.max(0, top) });
  updateLongStrip();
}
