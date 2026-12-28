/* openLitfass – toolbar of the list
   [‹] [today] [from – to] [›] … [filter button] [day | weekend | period].
   On narrow windows the dates have a row of their own, the period switch
   another one. */
import { t } from "../i18n.js";
import { ICON, svg } from "../icons.js";
import { editRange } from "../lib/dates.js";
import { dayHeading, dayWord, rangeText } from "../lib/format.js";
import { html, setHtml } from "../lib/html.js";
import { $, currentRange, el, instanceNow, state, todayISO } from "../state.js";

// Button with an icon: the label is its name and its tooltip.
/**
 * @param {string} className
 * @param {string | import("../lib/html.js").Html} attributes
 * @param {string} label
 * @param {import("../lib/html.js").Html} content
 */
function iconButton(className, attributes, label, content) {
  return html`<button type="button" class="${className}" ${attributes} aria-label="${label}" title="${label}">${content}</button>`;
}

// One of three.
/**
 * @param {import("../lib/dates.js").Period} period
 * @param {import("../lib/html.js").Html} label
 */
function periodChoice(period, label) {
  return html`<label class="period-switch__choice"><input type="radio" name="period" value="${period}">${label}</label>`;
}

function periodSwitch() {
  return html`<fieldset class="period" id="periodSwitch"><legend class="sr-only">${t("period.label")}</legend>
    <div class="period-switch">
      ${periodChoice("day", html`<span>${t("period.day")}</span>`)}
      ${periodChoice("weekend", html`<span>${t("period.weekend")}</span>`)}
      ${periodChoice("period", html`<span>${t("period.label")}</span>`)}
    </div>
  </fieldset>`;
}

// One box for the dates of the period: its fields are those of the browser,
// named for screen readers only. With a search there is a text instead.
function dateBox() {
  return html`<div class="date-box" id="dateBox">
    <span class="date-box__day"></span>
    <input type="date" id="periodFrom" required>
    <span class="date-box__dash" aria-hidden="true">–</span>
    <input type="date" id="periodTo" required>
    <span class="date-box__text" id="dateText"></span>
  </div>`;
}

// The date as text, for the bar of one line on phones (ui/date-bar.js).
function dateLine() {
  return html`<button type="button" class="date-line" aria-expanded="false" aria-controls="dateNav"><span class="date-line__text"></span><span class="sr-only"> – ${t("period.pickDate")}</span></button>`;
}

/** Builds the toolbar. */
export function buildToolbar() {
  setHtml(el.dateNav, html`<div class="date-nav__row">
    ${iconButton("date-step", html`data-step="-1"`, t("period.earlier"), svg(ICON.back))}
    ${iconButton("date-step", "data-today", t("period.backToToday"), svg(ICON.calendarToday))}
    ${dateBox()}
    ${iconButton("date-step", html`data-step="1"`, t("period.later"), svg(ICON.forward))}
    ${dateLine()}
    ${iconButton("filter-toggle", html`id="filterToggle" aria-haspopup="dialog"`, t("filter.label"),
      html`${svg(ICON.filter)}<span class="badge" id="filterCount" hidden></span>`)}</div>
    ${periodSwitch()}`);
  for (const id of ["dateBox", "dateText", "filterToggle", "filterCount", "periodSwitch", "periodFrom", "periodTo"]) {
    /** @type {Record<string, HTMLElement>} */ (/** @type {unknown} */ (el))[id] = $(id);
  }
}

/** Shows the chosen period; with a search the list covers all days. */
export function syncToolbar() {
  if (!el.dateText) return;
  const today = todayISO();
  const range = currentRange();
  const isSearching = Boolean(state.search);
  el.dateText.textContent = isSearching ? t("period.allDates") : "";
  syncDates(range, today);
  const line = /** @type {Element} */ (el.dateNav.querySelector(".date-line__text"));
  const isDay = state.period === "day";
  line.textContent = isSearching ? t("period.allDates") : isDay ? dayHeading(range.from, instanceNow()) : rangeText(state.period, range);
  const name = /** @type {Element} */ (el.dateBox.querySelector(".date-box__day"));
  name.textContent = isDay ? dayWord(range.from, instanceNow()) : "";
  el.dateNav.classList.toggle("is-searching", isSearching);
  const isFirst = isSearching || range.from <= today;
  const dateButton = (/** @type {string} */ selector) => /** @type {HTMLButtonElement} */ (el.dateNav.querySelector(selector));
  dateButton('[data-step="-1"]').disabled = isFirst;
  dateButton("[data-today]").disabled = isFirst;
  dateButton('[data-step="1"]').disabled = isSearching;
  syncPeriod(isSearching);
}

/**
 * @param {{ from: string, to: string }} range
 * @param {string} today
 */
function syncDates(range, today) {
  const isDay = state.period === "day";
  const isFree = state.period === "period";
  el.dateBox.classList.toggle("is-day", isDay);
  nameField(el.periodFrom, isDay ? t("period.pickDate") : t("period.from"));
  nameField(el.periodTo, t("period.until"));
  el.periodFrom.min = today;
  el.periodTo.min = isFree ? range.from : today;
  // The latest day the field offers: as many days as a free period may have.
  el.periodTo.max = isFree ? editRange("to", "9999-12-31", range, today).to : "";
  // Only when it differs: writing a field while its date is typed starts over.
  if (el.periodFrom.value !== range.from) el.periodFrom.value = range.from;
  if (el.periodTo.value !== range.to) el.periodTo.value = range.to;
}

/**
 * @param {HTMLInputElement} field
 * @param {string} name Also its tooltip.
 */
function nameField(field, name) {
  field.setAttribute("aria-label", name);
  field.title = name;
}

/** @param {boolean} isSearching */
function syncPeriod(isSearching) {
  el.periodSwitch.disabled = isSearching;
  for (const choice of /** @type {NodeListOf<HTMLInputElement>} */ (el.periodSwitch.querySelectorAll('[name="period"]'))) {
    choice.checked = choice.value === state.period;
  }
}
