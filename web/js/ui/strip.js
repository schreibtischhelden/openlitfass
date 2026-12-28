/* openLitfass – the strip holds a running event only while its card is off
   screen. The list stays where it is while the strip grows and shrinks. */
import { isSeen, stripGap } from "../lib/strip.js";
import { el } from "../state.js";
import { coveredHeight, measureSticky, stuckHeight } from "./layout.js";

/** @type {Element[]} The cards of the strip's entries, in their order. */
let cards = [];
const seen = new Set();
/** @type {IntersectionObserver | null} */
let observer = null;
let observedMargin = "";
let gap = 0;

/** @param {number} height */
function setGap(height) {
  gap = height;
  el.viewList.style.marginTop = gap ? `${gap}px` : "";
}

/** For a list that is drawn anew. */
export function resetStripGap() { setGap(0); }

const isPinned = () => window.scrollY > 0 && el.toolbar.getBoundingClientRect().top <= stuckHeight(el.header) + 1;

/** @param {() => void} change Of the content or the height of the strip. */
export function changeStrip(change) {
  const before = el.longStrip.offsetHeight;
  change();
  setGap(stripGap(gap, before, el.longStrip.offsetHeight, isPinned()));
  measureSticky();
}

// The entry with the focus stays: it would be lost with it.
function showOffScreen() {
  if (el.toolbar.hidden || el.viewList.hidden) return;
  const items = [...el.longStrip.querySelectorAll("li")];
  const hide = items.map((item, i) => seen.has(cards[i]) && !item.contains(document.activeElement));
  if (items.every((item, i) => item.hidden === hide[i])) return;
  changeStrip(() => {
    items.forEach((item, i) => { item.hidden = hide[i]; });
    el.longStrip.hidden = hide.every(Boolean);
  });
}

// What the bars at the top and the navigation at the bottom cover does not count.
function observe() {
  const nav = document.getElementById("appNav");
  const bottom = nav && getComputedStyle(nav).position === "fixed" ? nav.offsetHeight : 0;
  const margin = `${-coveredHeight()}px 0px ${-bottom}px`;
  if (observer && margin === observedMargin) return;
  observer?.disconnect();
  observedMargin = margin;
  observer = new IntersectionObserver((entries) => {
    for (const entry of entries) {
      if (isSeen(entry)) seen.add(entry.target);
      else seen.delete(entry.target);
    }
    showOffScreen();
  }, { rootMargin: margin, threshold: [0, 0.5] });
  for (const card of cards) observer.observe(card);
}

/** @param {Element[]} list The cards of the events in the strip, in its order. */
export function followStrip(list) {
  if (list.length === cards.length && list.every((card, i) => card === cards[i])) return;
  cards = list;
  seen.clear();
  observer?.disconnect();
  observer = null;
  if (cards.length) observe();
}

/** Starts following the bar: its height and whether the page is at its top. */
export function watchStrip() {
  new ResizeObserver(() => { if (cards.length && !el.toolbar.hidden) observe(); }).observe(el.toolbar);
  el.longStrip.addEventListener("focusout", () => setTimeout(showOffScreen));
  // In view while the bar has its place in the page: there nothing is held back.
  const sentinel = document.createElement("div");
  sentinel.className = "strip-sentinel";
  el.toolbar.before(sentinel);
  new IntersectionObserver(([entry]) => { if (entry.isIntersecting && gap) setGap(0); }).observe(sentinel);
}
