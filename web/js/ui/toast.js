/* openLitfass – short message at the bottom of the page */
const VISIBLE_MS = 5000;
let timer = 0;

/**
 * Shows a message and has screen readers announce it. The box is always there,
 * only empty: they miss a region that appears together with its text.
 *
 * @param {string} text Nothing the visitor has to act on: it goes away.
 */
export function toast(text) {
  // An open dialog blocks the rest of the page, so it has a box of its own.
  const box = /** @type {Element} */ (document.querySelector("dialog[open] .toast") ?? document.getElementById("toast"));
  box.textContent = text;
  clearTimeout(timer);
  timer = setTimeout(() => {
    for (const each of document.querySelectorAll(".toast")) each.textContent = "";
  }, VISIBLE_MS);
}
