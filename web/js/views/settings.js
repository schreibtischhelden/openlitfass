/* openLitfass – settings, kept only on this device (device-settings.js)
   Every choice is stored at once. The list at the end shows what openLitfass
   has stored. */
import { settings } from "../device-settings.js";
import { t } from "../i18n.js";
import { sizeText } from "../lib/format.js";
import { escapeHtml } from "../lib/html.js";
import { el, saved } from "../state.js";
import { syncSavedCount } from "../ui/cards.js";
import { syncThemeToggle } from "../ui/theme.js";
import { toast } from "../ui/toast.js";

const EXTERNAL = [["click", t("settings.externalClick")], ["auto", t("settings.externalAuto")], ["off", t("settings.externalOff")]];
const CHOICES = {
  theme: [["system", t("settings.themeSystem")], ["light", t("settings.themeLight")], ["dark", t("settings.themeDark")]],
  maps: EXTERNAL,
  images: EXTERNAL
};

function settingHtml(name, label, hint) {
  const current = settings.get(name);
  const chips = CHOICES[name].map(([value, text]) =>
    `<label class="chip${value === current ? " is-active" : ""}">` +
    `<input type="radio" class="sr-only" name="setting-${name}" value="${value}"${value === current ? " checked" : ""}${settings.readOnly ? " disabled" : ""}>` +
    `${text}</label>`);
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

/** Draws the page. */
export function renderSettings() {
  const entries = settings.entries().map(entryHtml).join("");
  el.viewSettings.innerHTML =
    `<h1>${t("settings.label")}</h1><p>${t("settings.intro")}</p>` +
    (settings.readOnly ? `<p class="setting__warn" role="status">${t("settings.readOnly")}</p>` : "") +
    `<h2>${t("settings.appearance")}</h2>${settingHtml("theme", t("settings.theme"))}` +
    `<h2>${t("settings.external")}</h2><p>${t("settings.externalIntro")}</p>` +
    settingHtml("maps", t("settings.maps"), t("settings.mapsHint")) +
    settingHtml("images", t("settings.images"), t("settings.imagesHint")) +
    `<h2>${t("storage.heading")}</h2>` +
    (entries ? `<ul class="source-list local-data">${entries}</ul>` : `<p>${t("storage.none")}</p>`) +
    `<p><small>${t("storage.offlineCopy")}</small></p>` +
    `<p><button type="button" class="btn" id="clearAllData">${t("storage.clear")}</button></p>`;
}

function showChange(message) {
  syncThemeToggle();
  renderSettings();
  toast(message);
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
    if (remove) {
      settings.remove(remove.dataset.remove);
      if (remove.dataset.remove === saved.key) forgetSaved();
      showChange(t("storage.deleted"));
    } else if (e.target.closest("#clearAllData") && window.confirm(t("storage.clearConfirm"))) {
      settings.clearAll().then(() => {
        forgetSaved();
        showChange(t("storage.cleared"));
      });
    }
  });
}
