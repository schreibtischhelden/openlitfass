/* openLitfass – settings, kept only on this device (device-settings.js)
   Every choice is stored at once. The list at the end shows what openLitfass
   has stored. */
import { settings } from "../device-settings.js";
import { t } from "../i18n.js";
import { sizeText } from "../lib/format.js";
import { escapeHtml } from "../lib/html.js";
import { $, el, saved } from "../state.js";
import { syncSavedCount } from "../ui/cards.js";
import { syncThemeToggle } from "../ui/theme.js";
import { toast } from "../ui/toast.js";

const EXTERNAL = [["click", t("settings.externalClick")], ["auto", t("settings.externalAuto")], ["off", t("settings.externalOff")]];
const CHOICES = {
  theme: [["system", t("settings.themeSystem")], ["light", t("settings.themeLight")], ["dark", t("settings.themeDark")]],
  maps: EXTERNAL,
  images: EXTERNAL
};

// syncChoices shows which one is chosen.
function settingHtml(name, label, hint) {
  const chips = CHOICES[name].map(([value, text]) =>
    `<label class="chip"><input type="radio" class="sr-only" name="setting-${name}" value="${value}">${text}</label>`);
  return `<fieldset class="setting" data-setting="${name}"><legend>${label}</legend>` +
    (hint ? `<p class="setting__hint">${hint}</p>` : "") +
    `<div class="fp-chips">${chips.join("")}</div></fieldset>`;
}

function savedEventsLabel(value) {
  let count = 0;
  try {
    const ids = JSON.parse(value);
    if (Array.isArray(ids)) count = ids.length;
  } catch { /* broken entry: counts as empty */ }
  return t("storage.savedEvents", { count });
}

function entryLabel(key, value) {
  if (key === "openlitfass:settings") return t("storage.settings");
  if (key === "openlitfass:theme") return t("storage.legacyTheme");
  return key.startsWith("openlitfass:saved:") ? savedEventsLabel(value) : t("storage.otherEntry");
}

function entryHtml({ key, value }) {
  const size = new Blob([key + value]).size;
  return `<li><span>${escapeHtml(entryLabel(key, value))}<br><small><code>${escapeHtml(key)}</code> · ${sizeText(size)}</small></span>` +
    `<button type="button" class="btn btn--small" data-remove="${escapeHtml(key)}">${t("storage.delete")}</button></li>`;
}

function storageHtml() {
  const entries = settings.entries().map(entryHtml).join("");
  return entries ? `<ul class="source-list local-data">${entries}</ul>` : `<p>${t("storage.none")}</p>`;
}

function syncChoices() {
  $("settingsReadOnly").hidden = !settings.readOnly;
  for (const input of el.viewSettings.querySelectorAll("[data-setting] input")) {
    const isChosen = input.value === settings.get(input.closest("[data-setting]").dataset.setting);
    input.checked = isChosen;
    input.disabled = settings.readOnly;
    input.closest(".chip").classList.toggle("is-active", isChosen);
  }
}

/** Draws the page. */
export function renderSettings() {
  el.viewSettings.innerHTML =
    `<h1>${t("settings.label")}</h1><p>${t("settings.intro")}</p>` +
    `<p class="setting__warn" id="settingsReadOnly" role="status">${t("settings.readOnly")}</p>` +
    `<h2>${t("settings.appearance")}</h2>${settingHtml("theme", t("settings.theme"))}` +
    `<h2>${t("settings.external")}</h2><p>${t("settings.externalIntro")}</p>` +
    settingHtml("maps", t("settings.maps"), t("settings.mapsHint")) +
    settingHtml("images", t("settings.images"), t("settings.imagesHint")) +
    `<h2>${t("storage.heading")}</h2>` +
    `<div id="storedEntries">${storageHtml()}</div>` +
    `<p><small>${t("storage.offlineCopy")}</small></p>` +
    `<p><button type="button" class="btn" id="clearAllData">${t("storage.clear")}</button></p>`;
  syncChoices();
}

// Changes only what depends on the settings: the radio button or the button
// just used keeps the keyboard focus.
function showChange(message) {
  syncThemeToggle();
  syncChoices();
  $("storedEntries").innerHTML = storageHtml();
  toast(message);
}

function removeEntry(button) {
  const removeButtons = () => [...el.viewSettings.querySelectorAll("[data-remove]")];
  const position = removeButtons().indexOf(button);
  const key = button.dataset.remove;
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
    const group = e.target.closest("input[type=radio]")?.closest("[data-setting]");
    if (!group) return;
    settings.set(group.dataset.setting, e.target.value);
    showChange(t("settings.saved"));
  });
  el.viewSettings.addEventListener("click", (e) => {
    const remove = e.target.closest("[data-remove]");
    if (remove) removeEntry(remove);
    else if (e.target.closest("#clearAllData") && window.confirm(t("storage.clearConfirm"))) {
      settings.clearAll().then(() => {
        forgetSaved();
        showChange(t("storage.cleared"));
      });
    }
  });
}
