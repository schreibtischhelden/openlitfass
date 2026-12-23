/* openLitfass – paging by swiping, with the slide animation
   To the left is forward (dir 1), to the right is back (dir -1). */

const SLIDE_MS = 180;
const SETTLE_MS = SLIDE_MS + 20;
const EDGE_PX = 24;       // left to the back gesture of the system
const LOCK_PX = 10;       // movement that decides between paging and scrolling
const FLICK_PX = 30;
const FLICK_MS = 250;
const FAR_PX = 80;
const FAR_SHARE = 0.25;   // of the width of the view

let sliding = false;

/** @returns {boolean} Is a slide animation running? */
export function isSliding() { return sliding; }

function motionOk() { return !matchMedia("(prefers-reduced-motion: reduce)").matches; }

/** @param {HTMLElement} view */
function resetSlide(view) {
  Object.assign(view.style, { transition: "", transform: "", opacity: "" });
  view.classList.remove("is-sliding");
}

/**
 * Moves a view back that was dragged but does not page.
 *
 * @param {HTMLElement} view
 */
export function snapBack(view) {
  if (!view.classList.contains("is-sliding")) return;
  view.style.transition = `transform ${SLIDE_MS}ms ease-out`;
  view.style.transform = "";
  setTimeout(() => resetSlide(view), SETTLE_MS);
}

/**
 * Slides a view out, changes it and slides it in from the other side.
 *
 * @param {HTMLElement} view
 * @param {1 | -1} dir
 * @param {() => void} change
 */
export function slide(view, dir, change) {
  if (!motionOk()) { resetSlide(view); change(); return; }
  const shift = Math.round(view.offsetWidth * 0.35);
  sliding = true;
  view.classList.add("is-sliding");
  view.style.transition = `transform ${SLIDE_MS}ms ease-in, opacity ${SLIDE_MS}ms ease-in`;
  view.style.transform = `translateX(${-dir * shift}px)`;
  view.style.opacity = "0";
  setTimeout(() => {
    change();
    view.style.transition = "none";
    view.style.transform = `translateX(${dir * shift}px)`;
    void view.offsetWidth; // apply the start position before the transition
    view.style.transition = `transform ${SLIDE_MS}ms ease-out, opacity ${SLIDE_MS}ms ease-out`;
    view.style.transform = "";
    view.style.opacity = "";
    setTimeout(() => { resetSlide(view); sliding = false; }, SETTLE_MS);
  }, SLIDE_MS);
}

/**
 * Is a node, up to the limit, in an area that scrolls sideways itself? Then
 * swiping and arrow keys belong to that area.
 *
 * @param {Element} node
 * @param {Element} limit
 * @returns {boolean}
 */
export function inHorizontalScroller(node, limit) {
  for (let n = /** @type {Element | null} */ (node); n && n !== limit && n.nodeType === Node.ELEMENT_NODE; n = n.parentElement) {
    if (n.scrollWidth > n.clientWidth + 1 && /(auto|scroll)/.test(getComputedStyle(n).overflowX)) return true;
  }
  return false;
}

function isZoomed() { return Boolean(window.visualViewport && window.visualViewport.scale > 1.01); }

/** Zoomed in, a swipe moves the visible part: .is-zoomed allows that in the CSS. */
export function bindZoomState() {
  if (!window.visualViewport) return;
  const sync = () => document.documentElement.classList.toggle("is-zoomed", isZoomed());
  window.visualViewport.addEventListener("resize", sync);
  sync();
}

/** Pages a view by touch; mostly vertical movement scrolls as usual. */
export class Swipe {
  #view;
  #active;
  #canGo;
  #go;
  #touch = /** @type {{ x: number, y: number, dx: number, axis: "" | "x" | "y", time: number,
    hasNext: boolean, hasPrevious: boolean } | null} */ (null);

  /**
   * @param {HTMLElement} view
   * @param {object} paging
   * @param {() => boolean} paging.active Can the view be swiped now?
   * @param {(dir: 1 | -1) => boolean} paging.canGo Is there more in this direction?
   * @param {(dir: 1 | -1) => void} paging.go
   */
  constructor(view, { active, canGo, go }) {
    this.#view = view;
    this.#active = active;
    this.#canGo = canGo;
    this.#go = go;
    view.addEventListener("touchstart", (e) => this.#start(e), { passive: true });
    view.addEventListener("touchmove", (e) => this.#move(e), { passive: true });
    view.addEventListener("touchend", () => this.#end());
    view.addEventListener("touchcancel", () => this.#cancel());
  }

  /** @param {TouchEvent} e */
  #start(e) {
    this.#touch = null;
    if (!this.#active() || sliding || isZoomed() || e.touches.length !== 1) return;
    const { clientX: x, clientY: y } = e.touches[0];
    if (x < EDGE_PX || x > window.innerWidth - EDGE_PX || inHorizontalScroller(/** @type {Element} */ (e.target), this.#view)) return;
    this.#touch = { x, y, dx: 0, axis: "", time: Date.now(), hasNext: this.#canGo(1), hasPrevious: this.#canGo(-1) };
  }

  /** @param {TouchEvent} e */
  #move(e) {
    const touch = this.#touch;
    if (!touch) return;
    if (e.touches.length !== 1) { this.#cancel(); return; }
    const dx = e.touches[0].clientX - touch.x;
    const dy = e.touches[0].clientY - touch.y;
    if (!touch.axis) {
      if (Math.abs(dx) < LOCK_PX && Math.abs(dy) < LOCK_PX) return;
      touch.axis = Math.abs(dx) > Math.abs(dy) ? "x" : "y";
    }
    if (touch.axis !== "x") return;
    touch.dx = dx;
    if (!motionOk()) return;
    // At the end the view only gives way a little.
    const hasMore = dx < 0 ? touch.hasNext : touch.hasPrevious;
    this.#view.classList.add("is-sliding");
    this.#view.style.transition = "none";
    this.#view.style.transform = `translateX(${hasMore ? dx : dx / 4}px)`;
  }

  #end() {
    const touch = this.#touch;
    this.#touch = null;
    if (touch?.axis !== "x") return;
    const distance = Math.abs(touch.dx);
    const dir = touch.dx < 0 ? 1 : -1;
    const hasMore = dir > 0 ? touch.hasNext : touch.hasPrevious;
    const isFar = distance > Math.min(FAR_PX, this.#view.offsetWidth * FAR_SHARE);
    const isFlick = distance > FLICK_PX && Date.now() - touch.time < FLICK_MS;
    if ((isFar || isFlick) && hasMore) this.#go(dir);
    else snapBack(this.#view);
  }

  #cancel() {
    if (!this.#touch) return;
    this.#touch = null;
    snapBack(this.#view);
  }
}
