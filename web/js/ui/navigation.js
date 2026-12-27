/* openLitfass – navigation at the bottom of phones
   Out of the way while the visitor scrolls down, back when they scroll up and
   at the end of the page. The CSS decides whether it is at the bottom at all
   and keeps it in sight while it has the keyboard focus (style.css). */
import { el } from "../state.js";

const MIN_PX = 8; // smaller movements are no scrolling, just an unsteady finger

let settledAt = 0;
/** @type {(y: number, moved: number) => void} */
let follow = () => {};

const pageEnd = () => Math.max(0, document.documentElement.scrollHeight - window.innerHeight);

// Without the part beyond the page that Safari shows while it bounces back.
const position = () => Math.min(Math.max(0, window.scrollY), pageEnd());

/** Shows the navigation; the app has scrolled, not the visitor. */
export function settleNavigation() {
  settledAt = position();
  el.appNav.classList.remove("is-away");
  follow(settledAt, 0);
}

function onScroll() {
  const y = position();
  const moved = y - settledAt;
  const isAtEnd = y >= pageEnd() - MIN_PX;
  if (!isAtEnd && Math.abs(moved) < MIN_PX) return;
  settledAt = y;
  el.appNav.classList.toggle("is-away", moved > 0 && !isAtEnd);
  follow(y, moved);
}

/**
 * Follows the scrolling of the page.
 *
 * @param {typeof follow} onMove Told of every scroll, with what the visitor
 *   moved, and of the scrolls of the app.
 */
export function bindNavigation(onMove) {
  follow = onMove;
  window.addEventListener("scroll", onScroll, { passive: true });
}
