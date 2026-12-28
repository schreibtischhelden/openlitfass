/* openLitfass – the date bar of a phone while scrolling
   Down the page it is one line with the date as text between the date buttons
   and the filter button (toolbar.css), full again at the top of the page, on a
   tap on the date and when the keyboard or a screen reader reaches one of its
   fields. The space it frees stays in the page as a margin, so nothing jumps. */
import { collapses } from "../lib/date-bar.js";
import { el } from "../state.js";
import { measureSticky } from "./layout.js";

const COLLAPSED = "is-collapsed";

const isCollapsed = () => el.toolbar.classList.contains(COLLAPSED);

// Shows the whole date bar.
function expandDateBar() {
  if (!isCollapsed()) return;
  el.toolbar.classList.remove(COLLAPSED);
  el.toolbar.style.marginBottom = "";
  measureSticky();
}

// Only where it sticks, and in a layout in which one line is lower.
function collapseDateBar() {
  if (isCollapsed() || getComputedStyle(el.toolbar).position !== "sticky") return;
  const full = el.toolbar.offsetHeight;
  el.toolbar.classList.add(COLLAPSED);
  const saving = full - el.toolbar.offsetHeight;
  if (saving <= 0) { el.toolbar.classList.remove(COLLAPSED); return; }
  el.toolbar.style.marginBottom = `${saving}px`;
  measureSticky();
}

// The height that collapsing saves, before and after.
function savingNow() {
  if (isCollapsed()) return Number.parseFloat(el.toolbar.style.marginBottom);
  // The full bar less its first row with the padding around it; the strip of
  // running events stays as it is.
  const row = /** @type {HTMLElement | null} */ (el.dateNav.querySelector(".date-step"));
  return row ? el.toolbar.offsetHeight - el.longStrip.offsetHeight - row.offsetHeight - 2 * row.offsetTop : 0;
}

/**
 * @param {number} y Position of the page.
 * @param {number} moved How far the visitor has scrolled, 0 for the app.
 */
export function followScroll(y, moved) {
  if (el.toolbar.hidden) return;
  // A field with the focus ring stays in sight.
  if (moved > 0 && el.dateNav.querySelector(":is(.date-box, .period) :focus-visible")) return;
  const top = el.header.offsetTop + el.header.offsetHeight;
  if (collapses(isCollapsed(), { y, moved, top, saving: savingNow() })) collapseDateBar();
  else expandDateBar();
}

/** Listens to the date bar; it is built already. */
export function bindDateBar() {
  // Another width may mean another layout. The height alone changes while a phone
  // scrolls, as its address bar comes and goes.
  let width = window.innerWidth;
  window.addEventListener("resize", () => {
    if (window.innerWidth === width) return;
    width = window.innerWidth;
    expandDateBar();
  });
  el.dateNav.addEventListener("click", (e) => {
    if (!(/** @type {Element} */ (e.target).closest(".date-line"))) return;
    expandDateBar();
    // Without a pointer the focus would be lost with the line.
    if (e.detail === 0) {
      const field = el.dateNav.classList.contains("is-searching") ? el.filterToggle : el.periodFrom;
      field.focus({ preventScroll: true });
    }
  });
  el.dateNav.addEventListener("focusin", (e) => {
    if (/** @type {Element} */ (e.target).closest(".date-box, .period")) expandDateBar();
  });
}
