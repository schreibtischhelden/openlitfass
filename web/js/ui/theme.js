/* openLitfass – light/dark button in the header
   Without a choice the page follows the system. The button is a shortcut for
   the setting "theme" (device-settings.js puts data-theme on <html>); a
   choice that equals the system is stored as "system", so that the page goes
   on following it. */
import { settings } from "../device-settings.js";
import { t } from "../i18n.js";

// Asked for only when needed: the unit tests load this file without a window.
const systemDark = () => window.matchMedia("(prefers-color-scheme: dark)");
const button = () => /** @type {HTMLElement} */ (document.getElementById("themeToggle"));

/** @returns {boolean} Does the page show its dark colours? */
export function isDark() {
  const theme = document.documentElement.getAttribute("data-theme");
  return theme ? theme === "dark" : systemDark().matches;
}

/**
 * Calls back when the colours may have changed, by the setting or the system.
 *
 * @param {() => void} callback Stays for as long as the page.
 */
export function onSchemeChange(callback) {
  systemDark().addEventListener?.("change", callback);
  new MutationObserver(callback).observe(document.documentElement, { attributeFilter: ["data-theme"] });
}

/** Shows the current theme on the button. */
export function syncThemeToggle() {
  const dark = isDark();
  button().classList.toggle("is-dark", dark);
  button().setAttribute("aria-pressed", String(dark));
  button().title = dark ? t("theme.toLight") : t("theme.toDark");
}

function toggleTheme() {
  const next = isDark() ? "light" : "dark";
  const system = systemDark().matches ? "dark" : "light";
  settings.set("theme", next === system ? "system" : next);
  syncThemeToggle();
}

/**
 * Binds the button.
 *
 * @param {() => void} [onChange] Called after the visitor chose a colour scheme.
 */
export function bindThemeToggle(onChange = () => {}) {
  button().addEventListener("click", () => {
    toggleTheme();
    onChange();
  });
  systemDark().addEventListener?.("change", syncThemeToggle);
  syncThemeToggle();
}
