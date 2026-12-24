/* openLitfass – settings, kept only on this device (device-settings.js)
   Every choice is stored at once. The list at the end shows what openLitfass
   has stored. */
import { settings } from "../device-settings.js";
import { t } from "../i18n.js";
import { sizeText } from "../lib/format.js";
import { html, setHtml } from "../lib/html.js";
import { $, el, saved } from "../state.js";
import { syncSavedCount } from "../ui/cards.js";
import { syncThemeToggle } from "../ui/theme.js";
import { toast } from "../ui/toast.js";

// The language has no control here yet: the menu of the header will set it.
/** @typedef {Exclude<import("../device-settings.js").Setting, "language">} Setting */

const EXTERNAL = [["click", t("settings.externalClick")], ["auto", t("settings.externalAuto")], ["off", t("settings.externalOff")]];
/** @type {Record<Setting, string[][]>} */
const CHOICES = {
  theme: [["system", t("settings.themeSystem")], ["light", t("settings.themeLight")], ["dark", t("settings.themeDark")]],
  maps: EXTERNAL,
  images: EXTERNAL
};

// syncChoices shows which one is chosen.
/**
 * @param {Setting} name
 * @param {string} label
 * @param {string} [hint]
 */
function settingHtml(name, label, hint) {
  const chips = CHOICES[name].map(([value, text]) =>
    html`<label class="chip"><input type="radio" class="sr-only" name="setting-${name}" value="${value}">${text}</label>`);
  return html`<fieldset class="setting" data-setting="${name}"><legend>${label}</legend>
    ${hint ? html`<p class="setting__hint">${hint}</p>` : ""}
    <div class="fp-chips">${chips}</div></fieldset>`;
}

/** @param {string} value */
function savedEventsLabel(value) {
  let count = 0;
  try {
    const ids = JSON.parse(value);
    if (Array.isArray(ids)) count = ids.length;
  } catch { /* broken entry: counts as empty */ }
  return t("storage.savedEvents", { count });
}

/**
 * @param {string} key
 * @param {string} value
 */
function entryLabel(key, value) {
  if (key === "openlitfass:settings") return t("storage.settings");
  if (key === "openlitfass:theme") return t("storage.legacyTheme");
  return key.startsWith("openlitfass:saved:") ? savedEventsLabel(value) : t("storage.otherEntry");
}

/** @param {{ key: string, value: string }} entry */
function entryHtml({ key, value }) {
  const size = new Blob([key + value]).size;
  return html`<li><span>${entryLabel(key, value)}<br><small><code>${key}</code> · ${sizeText(size)}</small></span>
    <button type="button" class="btn btn--small" data-remove="${key}">${t("storage.delete")}</button></li>`;
}

function storageHtml() {
  const entries = settings.entries().map(entryHtml);
  return entries.length ? html`<ul class="source-list local-data">${entries}</ul>` : html`<p>${t("storage.none")}</p>`;
}

function syncChoices() {
  $("settingsReadOnly").hidden = !settings.readOnly;
  for (const input of /** @type {NodeListOf<HTMLInputElement>} */ (el.viewSettings.querySelectorAll("[data-setting] input"))) {
    const group = /** @type {HTMLElement} */ (input.closest("[data-setting]"));
    const isChosen = input.value === settings.get(/** @type {Setting} */ (group.dataset.setting));
    input.checked = isChosen;
    input.disabled = settings.readOnly;
    /** @type {Element} */ (input.closest(".chip")).classList.toggle("is-active", isChosen);
  }
}

/** Draws the page. */
export function renderSettings() {
  setHtml(el.viewSettings, html`
    <h1>${t("settings.label")}</h1><p>${t("settings.intro")}</p>
    <p class="setting__warn" id="settingsReadOnly" role="status">${t("settings.readOnly")}</p>
    <h2>${t("settings.appearance")}</h2>${settingHtml("theme", t("settings.theme"))}
    <h2>${t("settings.external")}</h2><p>${t("settings.externalIntro")}</p>
    ${settingHtml("maps", t("settings.maps"), t("settings.mapsHint"))}
    ${settingHtml("images", t("settings.images"), t("settings.imagesHint"))}
    <h2>${t("storage.heading")}</h2>
    <div id="storedEntries">${storageHtml()}</div>
    <p><small>${t("storage.offlineCopy")}</small></p>
    <p><button type="button" class="btn" id="clearAllData">${t("storage.clear")}</button></p>`);
  syncChoices();
}

// Changes only what depends on the settings: the radio button or the button
// just used keeps the keyboard focus.
/** @param {string} message */
function showChange(message) {
  syncThemeToggle();
  syncChoices();
  setHtml($("storedEntries"), storageHtml());
  toast(message);
}

/** @param {HTMLElement} button */
function removeEntry(button) {
  const removeButtons = () => [.../** @type {NodeListOf<HTMLElement>} */ (el.viewSettings.querySelectorAll("[data-remove]"))];
  const position = removeButtons().indexOf(button);
  const key = /** @type {string} */ (button.dataset.remove);
  settings.remove(key);
  if (key === saved.key) forgetSaved();
  showChange(t("storage.deleted"));
  // Its button is gone: go on with the entry that took its place.
  (removeButtons()[position] ?? removeButtons().at(-1) ?? $("clearAllData")).focus();
}

function forgetSaved() {
  saved.clear();
  syncSavedCount();
}

/** Binds the choices and the delete buttons. */
export function bindSettings() {
  el.viewSettings.addEventListener("change", (e) => {
    const radio = /** @type {HTMLInputElement | null} */ (/** @type {Element} */ (e.target).closest("input[type=radio]"));
    const group = /** @type {HTMLElement | null | undefined} */ (radio?.closest("[data-setting]"));
    if (!radio || !group) return;
    settings.set(/** @type {Setting} */ (group.dataset.setting), radio.value);
    showChange(t("settings.saved"));
  });
  el.viewSettings.addEventListener("click", (e) => {
    const target = /** @type {Element} */ (e.target);
    const remove = /** @type {HTMLElement | null} */ (target.closest("[data-remove]"));
    if (remove) removeEntry(remove);
    else if (target.closest("#clearAllData") && window.confirm(t("storage.clearConfirm"))) {
      settings.clearAll().then(() => {
        forgetSaved();
        showChange(t("storage.cleared"));
      });
    }
  });
}
