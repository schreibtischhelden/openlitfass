/* openLitfass – entry of every static page (templates/layout.html): the header
   of the app, as far as it needs JavaScript. */
import { bindThemeToggle } from "./ui/theme.js";

// On narrow windows the lens opens the search field. Without this it is a
// plain link to the field, which the CSS then shows.
function bindSearchToggle() {
  const toggle = /** @type {HTMLElement} */ (document.getElementById("searchToggle"));
  const bar = /** @type {HTMLElement} */ (document.getElementById("searchBar"));
  toggle.addEventListener("click", (e) => {
    e.preventDefault();
    bar.classList.add("is-open");
    /** @type {HTMLInputElement} */ (bar.querySelector("input")).focus();
  });
}

bindThemeToggle();
bindSearchToggle();
