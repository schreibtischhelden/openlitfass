/* openLitfass – the strip holds a running event only while its card is off
   screen. It lies over the list below the date bar, so nothing in the page moves
   when it grows or shrinks. */
import { isSeen } from "../lib/strip.js";
import { el } from "../state.js";
import { coveredHeight, measureSticky } from "./layout.js";

const DURATION_MS = 200;
// Until the bar has its new height the observer keeps the old one.
const SETTLE_MS = DURATION_MS + 50;
const reducedMotion = window.matchMedia("(prefers-reduced-motion: reduce)");

/** @type {Element[]} The cards of the strip's entries, in their order. */
let cards = [];
const seen = new Set();
/** @type {IntersectionObserver | null} */
let observer = null;
let observedMargin = "";
// Room above the list for the strip as it is at the top of the page.
let room = 0;
// The first answer for a new list changes the strip at once: nothing was on
// screen before.
let isNew = true;
/** @type {WeakMap<HTMLElement, boolean>} Whether a part of the strip is to be seen. */
const shown = new WeakMap();

/** @param {number} height */
function setRoom(height) {
  room = height;
  document.documentElement.style.setProperty("--strip-room", `${room}px`);
}

/** @returns {Element[]} The cards below the screen while the page is at its top. */
function belowAtTop() {
  const nav = document.getElementById("appNav");
  const end = window.innerHeight - (nav && getComputedStyle(nav).position === "fixed" ? nav.offsetHeight : 0);
  return cards.filter((card) => {
    const { top, height } = card.getBoundingClientRect();
    return top + window.scrollY + height / 2 > end;
  });
}

// The strip is as wide as the cards and stands above them, whatever the layout.
// A slide moves the view aside while its list changes: that offset does not count.
function align() {
  const list = cards[0]?.closest(".event-list");
  if (!list || el.toolbar.hidden || el.viewList.hidden) return;
  const { left, width } = list.getBoundingClientRect();
  const slid = new DOMMatrixReadOnly(getComputedStyle(el.viewList).transform).m41;
  el.longStrip.style.left = `${left - slid - el.toolbar.getBoundingClientRect().left}px`;
  el.longStrip.style.width = `${width}px`;
}

// At the top of the page nothing can be scrolled out from under the strip: the
// list starts below the entries it holds there, those of the cards further down.
function holdRoom() {
  if (el.toolbar.hidden || el.viewList.hidden) return;
  const items = [...el.longStrip.querySelectorAll("li")];
  if (!items.length) { setRoom(0); return; }
  align();
  const before = room;
  const state = items.map((item) => item.hidden);
  const wasHidden = el.longStrip.hidden;
  /** @param {boolean[]} held */
  const heightWith = (held) => {
    items.forEach((item, i) => { item.hidden = !held[i]; });
    el.longStrip.hidden = !held.some(Boolean);
    return el.longStrip.offsetHeight;
  };
  setRoom(heightWith(items.map(() => true)));
  // Twice: with less room the cards stand higher.
  for (let pass = 0; pass < 2; pass++) {
    const below = belowAtTop();
    setRoom(heightWith(cards.map((card) => below.includes(card))));
  }
  items.forEach((item, i) => { item.hidden = state[i]; });
  el.longStrip.hidden = wasHidden;
  // What is on screen stays there.
  if (before !== room && window.scrollY > 0) window.scrollBy(0, room - before);
}

/** @param {() => void} change Of the content of the strip, without a transition. */
export function changeStrip(change) {
  for (const animation of el.longStrip.getAnimations()) animation.cancel();
  change();
  shown.delete(el.longStrip);
  measureSticky();
}

/** @param {HTMLElement} part */
const isShown = (part) => shown.get(part) ?? !part.hidden;

/**
 * Lets the strip or one of its entries grow from nothing or shrink to it.
 *
 * @param {HTMLElement} part
 * @param {boolean} isToShow
 * @param {boolean} isAnimated
 */
function show(part, isToShow, isAnimated) {
  if (isShown(part) === isToShow) return;
  shown.set(part, isToShow);
  const size = () => ({
    height: `${part.offsetHeight}px`, paddingBottom: getComputedStyle(part).paddingBottom, opacity: getComputedStyle(part).opacity
  });
  const none = { height: "0px", paddingBottom: "0px", opacity: "0" };
  const from = part.hidden ? none : size();
  for (const animation of part.getAnimations()) animation.cancel();
  part.hidden = false;
  if (!isAnimated || reducedMotion.matches) {
    part.hidden = !isToShow;
    return;
  }
  const animation = part.animate([from, isToShow ? size() : none],
    { duration: DURATION_MS, easing: "ease-out", fill: isToShow ? "none" : "forwards" });
  if (isToShow) return;
  animation.onfinish = () => {
    part.hidden = true;
    animation.cancel();
  };
}

// The entry with the focus stays: it would be lost with it.
function showOffScreen() {
  if (el.toolbar.hidden || el.viewList.hidden) return;
  const items = [...el.longStrip.querySelectorAll("li")];
  if (!items.length) return;
  const wanted = items.map((item, i) => !seen.has(cards[i]) || item.contains(document.activeElement));
  const isAnimated = !isNew;
  if (isNew) holdRoom();
  isNew = false;
  const isBarWanted = wanted.some(Boolean);
  // The strip as a whole comes and goes with its entries in place.
  const isWhole = isShown(el.longStrip) !== isBarWanted;
  if (isBarWanted) items.forEach((item, i) => { show(item, wanted[i], isAnimated && !isWhole); });
  show(el.longStrip, isBarWanted, isAnimated);
  measureSticky();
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
      if (isSeen(entry, seen.has(entry.target))) seen.add(entry.target);
      else seen.delete(entry.target);
    }
    showOffScreen();
  }, { rootMargin: margin, threshold: [0, 0.33, 0.5] });
  for (const card of cards) observer.observe(card);
}

/** @param {Element[]} list The cards of the events in the strip, in its order. */
export function followStrip(list) {
  if (list.length === cards.length && list.every((card, i) => card === cards[i])) {
    holdRoom();
    return;
  }
  cards = list;
  seen.clear();
  isNew = true;
  observer?.disconnect();
  observer = null;
  if (!cards.length) {
    setRoom(0);
    return;
  }
  holdRoom();
  observe();
}

/** Starts following the heights of the strip and the bar. */
export function watchStrip() {
  let timer = 0;
  const later = () => {
    clearTimeout(timer);
    timer = setTimeout(() => { if (cards.length && !el.toolbar.hidden) observe(); }, SETTLE_MS);
  };
  // Each step of a transition moves what sticks below the strip.
  new ResizeObserver(() => {
    measureSticky();
    later();
  }).observe(el.longStrip, { box: "border-box" });
  new ResizeObserver(later).observe(el.toolbar);
  // The column of the list changes with the window and the filters.
  new ResizeObserver(align).observe(el.viewList);
  el.longStrip.addEventListener("focusout", () => setTimeout(showOffScreen));
}
