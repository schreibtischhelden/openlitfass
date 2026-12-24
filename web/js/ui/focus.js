/* openLitfass – keyboard focus when a part of the page changes */

/** @typedef {{ selector: string, fallback: string, top: number }} FocusKey */

// Attributes that name a control across a redraw.
const NAMES = ["id", "data-star", "href", "data-day"];

/**
 * Remembers the focused control below root.
 *
 * @param {HTMLElement} root
 * @returns {FocusKey | null} null when the focus is elsewhere.
 */
export function focusKey(root) {
  const active = document.activeElement;
  if (!active || active === root || !root.contains(active)) return null;
  const name = NAMES.find((attribute) => active.hasAttribute(attribute));
  if (!name) return null;
  // The strip of long events links to the same addresses as the cards.
  const value = CSS.escape(/** @type {string} */ (active.getAttribute(name)));
  const type = active.classList[0] ? `.${CSS.escape(active.classList[0])}` : "";
  return {
    selector: `${type}[${name}="${value}"]`,
    fallback: `[${name}="${value}"]`,
    top: active.getBoundingClientRect().top
  };
}

/**
 * Focuses the same control again, at the same place on the screen. When it is
 * gone, another link to the same address gets the focus, without scrolling:
 * the card, when its entry in the strip of long events has ended.
 *
 * @param {HTMLElement} root
 * @param {FocusKey} key
 */
export function restoreFocus(root, { selector, fallback, top }) {
  const visible = (/** @type {string} */ query) => [.../** @type {NodeListOf<HTMLElement>} */ (root.querySelectorAll(query))].find((e) => e.getClientRects().length > 0);
  const same = visible(selector);
  const target = same ?? visible(fallback);
  if (!target || target === document.activeElement) return;
  focusElement(target);
  if (same) window.scrollBy({ top: target.getBoundingClientRect().top - top });
}

/**
 * Moves the focus to an element that cannot be reached with the Tab key, such
 * as a heading. Does not scroll.
 *
 * @param {HTMLElement} element
 */
export function focusText(element) {
  element.tabIndex = -1;
  element.focus({ preventScroll: true });
}

// Like focusText, but a control keeps its place in the order of the Tab key.
/** @param {HTMLElement} element */
function focusElement(element) {
  if (element.matches("a[href], button, input, select, textarea")) element.focus({ preventScroll: true });
  else focusText(element);
}

/**
 * Moves the focus to a control or a text and scrolls only when that is
 * outside the window.
 *
 * @param {HTMLElement} element
 */
export function focusShown(element) {
  focusElement(element);
  const { top, bottom } = element.getBoundingClientRect();
  if (bottom < 0 || top > window.innerHeight) element.scrollIntoView({ block: "center" });
}

/**
 * Runs a change the visitor asked for. When the control that has the focus is
 * gone, hidden or disabled afterwards, the focus goes on at next() instead of
 * the start of the page. A focus the change has moved itself stays.
 *
 * @param {() => void} change
 * @param {() => HTMLElement | null | undefined} next Looked up after the change.
 */
export function moveLostFocus(change, next) {
  const control = document.activeElement;
  change();
  if (!(control instanceof HTMLElement) || control === document.body) return;
  if (document.activeElement !== control && document.activeElement !== document.body) return;
  if (control.isConnected && control.getClientRects().length > 0 && !control.matches(":disabled")) return;
  const target = next();
  if (target) focusShown(target);
}
