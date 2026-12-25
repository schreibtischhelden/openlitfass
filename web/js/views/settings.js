/* openLitfass – settings, kept only on this device (device-settings.js)
   A section of the page "Über" (about.js). Every choice is stored at once. The
   last row shows what openLitfass has stored; nothing is deleted without
   naming it and asking first. */
import { settings } from "../device-settings.js";
import { t } from "../i18n.js";
import { sizeText } from "../lib/format.js";
import { html, setHtml } from "../lib/html.js";
import { mapSource } from "../lib/map-source.js";
import { $, el, saved } from "../state.js";
import { syncSavedCount } from "../ui/cards.js";
import { createDialog, openDialog } from "../ui/dialog.js";
import { languageVersions, switchLanguage, versionAddress } from "../ui/language-menu.js";
import { mapsMode } from "../ui/map.js";
import { syncThemeToggle } from "../ui/theme.js";
import { toast } from "../ui/toast.js";

// The language is chosen with links, see ui/language-menu.js.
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

function languageHtml() {
  const links = languageVersions().map(({ code, name, url, current }) =>
    html`<a class="chip${current ? " is-active" : ""}" href="${versionAddress(url, location)}" hreflang="${code}" lang="${code}"${
      current ? html` aria-current="true"` : ""}>${name}</a>`);
  if (!links.length) return "";
  return html`<fieldset class="setting"><legend>${t("settings.language")}</legend><div class="fp-chips">${links}</div></fieldset>`;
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

/** @param {{ key: string, value: string }} entry */
function entryLabel({ key, value }) {
  if (key === "openlitfass:settings") return t("storage.settings");
  if (key === "openlitfass:theme") return t("storage.legacyTheme");
  return key.startsWith("openlitfass:saved:") ? savedEventsLabel(value) : t("storage.otherEntry");
}

/** @param {{ key: string, value: string }} entry */
function entryHtml(entry) {
  const { key, value } = entry;
  const label = entryLabel(entry);
  const size = new Blob([key + value]).size;
  return html`<li><span>${label}<br><small><code>${key}</code> · ${sizeText(size)}</small></span>
    <button type="button" class="btn btn--small" data-remove="${key}" aria-label="${t("storage.delete")}: ${label}">${t("storage.delete")}</button></li>`;
}

function storageHtml() {
  const entries = settings.entries().map(entryHtml);
  return entries.length ? html`<ul class="source-list local-data">${entries}</ul>` : html`<p>${t("storage.none")}</p>`;
}

function mapsHint() {
  const source = mapSource();
  return source?.isOwn ? t("settings.mapsHintOwn") : t("settings.mapsHint", { host: source?.host ?? "" });
}

/** @returns {import("../lib/html.js").Html} The section; syncSettings fills in the choices. */
export function settingsHtml() {
  return html`<section class="settings" id="settingsSection" aria-labelledby="settingsHeading">
    <h2 id="settingsHeading">${t("settings.label")}</h2>
    <p class="setting__warn" id="settingsReadOnly" role="status" hidden>${t("settings.readOnly")}</p>
    ${languageHtml()}
    ${settingHtml("theme", t("settings.theme"))}
    <details class="disclosure"><summary>${t("settings.external")}</summary>
      <p>${mapSource()?.isOwn ? t("settings.externalIntroImages") : t("settings.externalIntro")}</p>
      ${settingHtml("maps", t("settings.maps"), mapsHint())}
      ${settingHtml("images", t("settings.images"), t("settings.imagesHint"))}</details>
    <details class="disclosure"><summary>${t("storage.heading")}</summary>
      <p>${t("settings.intro")}</p>
      <div id="storedEntries"></div>
      <p>${t("storage.offlineCopy")}</p></details>
    <button type="button" class="btn" id="clearAllData">${t("storage.clear")}</button></section>`;
}

/**
 * Shows the current settings and entries, if the section is on the page.
 * Changes only what depends on them: the control just used keeps the focus.
 */
export function syncSettings() {
  if (!$("settingsSection")) return;
  $("settingsReadOnly").hidden = !settings.readOnly;
  for (const input of /** @type {NodeListOf<HTMLInputElement>} */ (el.viewAbout.querySelectorAll("[data-setting] input"))) {
    const group = /** @type {HTMLElement} */ (input.closest("[data-setting]"));
    const name = /** @type {Setting} */ (group.dataset.setting);
    const isChosen = input.value === (name === "maps" ? mapsMode() : settings.get(name));
    input.checked = isChosen;
    input.disabled = settings.readOnly;
    /** @type {Element} */ (input.closest(".chip")).classList.toggle("is-active", isChosen);
  }
  setHtml($("storedEntries"), storageHtml());
}

/** @param {string} message */
function showChange(message) {
  syncThemeToggle();
  syncSettings();
  toast(message);
}

const showSaved = () => showChange(t("settings.saved"));

// Not window.confirm: it cannot name the data in a list, and embedded browsers
// may suppress it.
/**
 * Asks before something is deleted.
 *
 * @param {string[]} items What would be deleted.
 * @param {() => void} onConfirm
 */
function confirmDelete(items, onConfirm) {
  const dialog = createDialog("confirmDialog", "confirmHead");
  dialog.setAttribute("aria-describedby", "confirmItems");
  setHtml(dialog, html`
    <h2 id="confirmHead">${t("storage.confirm")}</h2>
    <div id="confirmItems"><ul>${items.map((item) => html`<li>${item}</li>`)}</ul>
    <p class="dialog__hint">${t("storage.confirmHint")}</p></div>
    <form method="dialog"><button class="btn" value="cancel">${t("common.cancel")}</button>
      <button class="btn btn--danger" value="delete">${t("storage.delete")}</button></form>`);
  // By then the focus is back on the button that asked.
  dialog.addEventListener("close", () => {
    dialog.remove();
    if (dialog.returnValue === "delete") onConfirm();
  });
  openDialog(dialog);
}

function forgetSaved() {
  saved.clear();
  syncSavedCount();
}

/** @param {string} key */
function removeEntry(key) {
  const removeButtons = () => [.../** @type {NodeListOf<HTMLElement>} */ (el.viewAbout.querySelectorAll("[data-remove]"))];
  const position = removeButtons().findIndex((button) => button.dataset.remove === key);
  settings.remove(key);
  if (key === saved.key) forgetSaved();
  showChange(t("storage.deleted"));
  // Its button is gone: go on with the entry that took its place.
  (removeButtons()[position] ?? removeButtons().at(-1) ?? $("clearAllData")).focus();
}

/** @param {string} key */
function askRemove(key) {
  const entry = settings.entries().find((each) => each.key === key);
  if (entry) confirmDelete([entryLabel(entry)], () => removeEntry(key));
  else syncSettings(); // another tab was faster
}

async function clearAll() {
  await settings.clearAll();
  forgetSaved();
  showChange(t("storage.cleared"));
}

// The page of the chosen language opens; for the present one only the choice is stored.
/** @param {HTMLAnchorElement} link */
function chooseLanguage(link) {
  switchLanguage(link.hreflang);
  if (link.hasAttribute("aria-current")) showSaved();
}

/** Binds the choices and the delete buttons. */
export function bindSettings() {
  el.viewAbout.addEventListener("change", (e) => {
    const radio = /** @type {HTMLInputElement | null} */ (/** @type {Element} */ (e.target).closest("input[type=radio]"));
    const group = /** @type {HTMLElement | null | undefined} */ (radio?.closest("[data-setting]"));
    if (!radio || !group) return;
    settings.set(/** @type {Setting} */ (group.dataset.setting), radio.value);
    showSaved();
  });
  el.viewAbout.addEventListener("click", (e) => {
    const target = /** @type {Element} */ (e.target);
    const language = /** @type {HTMLAnchorElement | null} */ (target.closest("a[hreflang]"));
    if (language && !e.ctrlKey && !e.metaKey && !e.shiftKey) {
      e.preventDefault();
      chooseLanguage(language);
      return;
    }
    const remove = /** @type {HTMLElement | null} */ (target.closest("[data-remove]"));
    if (remove) askRemove(/** @type {string} */ (remove.dataset.remove));
    else if (target.closest("#clearAllData")) {
      confirmDelete([...settings.entries().map(entryLabel), t("storage.offlineEntry")], clearAll);
    }
  });
}
