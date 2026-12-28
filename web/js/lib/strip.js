/* openLitfass – rules of the strip of running events (ui/strip.js) */

/**
 * @param {{ isIntersecting: boolean, intersectionRatio: number }} entry Of a
 *   card against the part of the window that nothing covers.
 * @param {boolean} wasSeen
 * @returns {boolean} Whether the card counts as on screen: from half of it, and
 *   then until about a third is left, so that it does not flicker at the edge.
 */
export function isSeen({ isIntersecting, intersectionRatio }, wasSeen) {
  // Just below the thresholds: browsers round the ratio.
  return isIntersecting && intersectionRatio >= (wasSeen ? 0.34 : 0.49);
}
