/* openLitfass – short message at the bottom of the page */
const VISIBLE_MS = 2500;
let timer = 0;

/** @param {string} text */
export function toast(text) {
  const box = /** @type {HTMLElement} */ (document.getElementById("toast"));
  box.textContent = text;
  box.hidden = false;
  clearTimeout(timer);
  timer = setTimeout(() => { box.hidden = true; }, VISIBLE_MS);
}
