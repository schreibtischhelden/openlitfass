/* openLitfass – rules of the strip of running events (ui/strip.js) */

/**
 * @param {{ isIntersecting: boolean, intersectionRatio: number }} entry Of a
 *   card against the part of the window that nothing covers.
 * @returns {boolean} Whether the card counts as on screen: half of it or more.
 */
export function isSeen({ isIntersecting, intersectionRatio }) {
  // Just below a half: browsers round the ratio.
  return isIntersecting && intersectionRatio >= 0.49;
}

/**
 * The room between the bar and the list that keeps the list where it is on the
 * screen while the strip changes its height.
 *
 * @param {number} gap The room so far.
 * @param {number} before Height of the strip before the change.
 * @param {number} after Height after it.
 * @param {boolean} isPinned Whether the bar stays at the top or is scrolled
 *   past. Else the list follows the strip.
 * @returns {number}
 */
export function stripGap(gap, before, after, isPinned) {
  return isPinned ? gap + before - after : 0;
}
