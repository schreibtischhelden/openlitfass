/* openLitfass – when the date bar of a phone is one line
   Pure function without DOM, see ui/date-bar.js. */

/**
 * The bar collapses while the visitor scrolls down and comes back in full at the
 * top of the page only, not already while they scroll up.
 *
 * @param {boolean} isCollapsed So far.
 * @param {{ y: number, moved: number, top: number, saving: number }} scroll In
 *   px: position of the page, how far the visitor has moved (0 for a scroll of
 *   the app), where the bar starts to stick, and the height that collapsing
 *   saves. Before the content has scrolled that far, collapsing would leave a
 *   gap below the bar.
 * @returns {boolean}
 */
export function collapses(isCollapsed, { y, moved, top, saving }) {
  if (y <= top) return false;
  if (moved > 0 && y >= top + saving) return true;
  return isCollapsed;
}
