/* openLitfass – changing the filters, the search and the period
   Everything that changes what the list shows, and the controls for it. */
import { t } from "./i18n.js";
import { periodStart, stepDay } from "./lib/dates.js";
import { toggleCategory } from "./lib/filter.js";
import { debounce } from "./lib/search.js";
import { $, currentRange, el, nextEventAfterRange, state, todayISO } from "./state.js";
import { syncFilters, toggleFilterPanel } from "./ui/filter-panel.js";
import { moveLostFocus } from "./ui/focus.js";
import { scrollToNow } from "./ui/layout.js";
import { Near } from "./ui/near.js";
import { Suggest } from "./ui/suggest.js";
import { syncToolbar } from "./ui/toolbar.js";
import { listStart, redrawList, refreshList, renderList } from "./views/list.js";
import { choosePlaceType, drawPlaces, refreshPlaces } from "./views/places.js";

/** @typedef {import("./lib/filter.js").Attribute} Attribute */

// With many results drawing the list takes far longer than a keystroke, so
// it waits for a pause. 300 ms is more than the usual time between two keys
// (about 240 ms).
const SEARCH_DELAY_MS = 300;
const searchRedraw = debounce(() => {
  if (state.view === "places") { drawPlaces(); return; }
  syncToolbar();
  showList();
}, SEARCH_DELAY_MS);

const isListView = () => state.view === "list" || state.view === "saved";

/** Draws the list, if it is the current view, with the text of the search. */
export function showList() {
  if (searchRedraw.pending()) {
    searchRedraw.cancel();
    syncToolbar();
  }
  if (isListView()) renderList();
}

/** Brings the time status of the list or of the places up to date, if one is the current view. */
export function refreshShownList() {
  if (state.view === "places") refreshPlaces();
  if (isListView() && !searchRedraw.pending()) refreshList();
}

/** Draws "Gemerkt" again after the saved list changed elsewhere, if it is the current view. */
export function refreshSavedView() {
  if (state.view === "saved") moveLostFocus(redrawList, listStart);
}

const activeFilterButtons = () => /** @type {HTMLElement[]} */ ([...el.activeFilters.querySelectorAll(".active-filter")]);

// Where the focus goes on when the control used is gone afterwards. Looked up
// before the change: then the control is still in its place.
/**
 * @param {Element} control
 * @returns {() => HTMLElement | null}
 */
function successorOf(control) {
  // A chosen filter of the toolbar: the one that took its place.
  const position = activeFilterButtons().indexOf(/** @type {HTMLElement} */ (control));
  if (position >= 0) {
    return () => {
      const left = activeFilterButtons();
      return left[position] ?? left.at(-1) ?? el.filterToggle;
    };
  }
  // "Früher" and "zurück zu heute" end at today, where only "Später" goes on.
  if (el.dateNav.contains(control)) return () => el.dateNav.querySelector('[data-step="1"]');
  // "zurücksetzen" of a group: its first choice.
  if (el.filterPanel.contains(control)) {
    const group = control.closest(".fp-group");
    return () => group?.querySelector(".chip") ?? null;
  }
  return el.viewList.contains(control) ? listStart : () => null;
}

/** @param {() => void} change */
function redraw(change) {
  moveLostFocus(change, successorOf(document.activeElement ?? document.body));
}

function applyFilters({ scroll = true } = {}) {
  redraw(() => {
    syncFilters();
    showList();
    if (scroll && isListView()) scrollToNow();
  });
}

const near = new Near(() => {
  applyFilters({ scroll: false });
  if (state.view === "places") drawPlaces();
});

/**
 * Chooses a period and writes it to the address, so that it can be shared,
 * without a new entry in the history for every step.
 *
 * @param {import("./lib/dates.js").Period} period
 * @param {string} day A day in the period; days before today count as today.
 */
export function setRange(period, day) {
  const today = todayISO();
  const first = periodStart(period, today);
  const wanted = periodStart(period, day);
  const start = wanted < first ? first : wanted;
  const isDefault = period === "tag" && start === today;
  state.period = period;
  // Today is kept as "", or yesterday would still count as today after midnight.
  state.anchor = isDefault ? "" : start;
  history.replaceState(null, "", isDefault ? location.pathname + location.search : `#${period}/${start}`);
  redraw(() => {
    syncToolbar();
    showList();
    scrollToNow();
  });
}

/**
 * @param {1 | -1} dir
 * @returns {boolean} Never before today; a search covers all days anyway.
 */
export function canStepRange(dir) {
  return !state.search && (dir > 0 || currentRange().from > todayISO());
}

/** @param {1 | -1} dir */
export function stepRange(dir) { setRange(state.period, stepDay(state.period, currentRange(), dir)); }

// The field searches the events, or the places on their pages. Each keeps its
// own text; the labels for the events are those of index.html.
const typed = { events: "", places: "" };
const eventsLabels = { placeholder: "", name: "" };
let searched = /** @type {keyof typeof typed} */ ("events");

function takeSearch() {
  const text = el.searchInput.value;
  typed[searched] = text;
  if (searched === "places") state.placeSearch = text.trim();
  else state.search = text.trim().toLowerCase();
  el.searchClear.hidden = !text.trim();
}

/** @param {string} text */
function setSearch(text) {
  el.searchInput.value = text;
  takeSearch();
}

/** Turns the search field to what the current view shows. */
export function syncSearchTarget() {
  const next = state.view === "places" || state.view === "place" ? "places" : "events";
  if (next === searched) return;
  searched = next;
  const isPlaces = searched === "places";
  el.searchInput.placeholder = isPlaces ? t("search.placesPlaceholder") : eventsLabels.placeholder;
  el.searchInput.setAttribute("aria-label", isPlaces ? t("search.placesLabel") : eventsLabels.name);
  setSearch(typed[searched]);
}

function redrawSearch() {
  searchRedraw.schedule();
  searchRedraw.flush();
}

/** @param {string | undefined} group data-clear of the button. */
function clearGroup(group) {
  if (group === "categories") state.categoriesOn.clear();
  if (group === "quick") state.attrsOn.clear();
  if (group === "near") near.clear();
  if (group === "search") setSearch("");
  applyFilters();
}

function resetFilters() {
  setSearch("");
  state.categoriesOn.clear();
  state.attrsOn.clear();
  near.clear();
  applyFilters();
}

// The button in the header of narrow windows; from 48rem on the field is
// always there (toolbar.css).
function toggleSearch() {
  const isOpen = el.searchBar.classList.toggle("is-open");
  el.searchToggle.setAttribute("aria-expanded", String(isOpen));
  if (isOpen) el.searchInput.focus();
  else if (state.search || state.placeSearch) {
    // Both: without the field nobody sees what the other view is searched for.
    Object.assign(typed, { events: "", places: "" });
    Object.assign(state, { search: "", placeSearch: "" });
    setSearch("");
    redrawSearch();
  }
}

function bindSearch() {
  eventsLabels.placeholder = el.searchInput.placeholder;
  eventsLabels.name = el.searchInput.getAttribute("aria-label") ?? "";
  const suggestions = new Suggest(el.searchInput, $("searchSuggest"), {
    onSubmit: () => searchRedraw.flush(),
    isOn: () => searched === "events",
    onPick: ({ type, label }) => {
      // A type is a category: it becomes a filter instead of a search text.
      const isCategory = type === "type";
      if (isCategory) state.categoriesOn.add(label);
      setSearch(isCategory ? "" : label);
      suggestions.close();
      syncToolbar();
      if (isCategory) applyFilters();
      else showList();
    }
  });
  el.searchToggle.addEventListener("click", toggleSearch);
  // Typed before the app was ready.
  setSearch(el.searchInput.value);
  el.searchInput.addEventListener("input", () => {
    takeSearch();
    searchRedraw.schedule();
    if (el.searchClear.hidden) searchRedraw.flush(); // emptied
    else if (searched === "places") {
      if (state.view === "place") location.hash = "orte";
    } else if (state.view !== "list") location.hash = "";
    suggestions.update();
  });
  el.searchClear.addEventListener("click", () => {
    if (searched === "events") clearGroup("search");
    else {
      setSearch("");
      redrawSearch();
    }
    el.searchInput.focus();
  });
}

/** @param {Event} e */
function onToolbarClick(e) {
  const button = /** @type {Element} */ (e.target).closest("button");
  if (!button || button.disabled) return;
  const { removeCategory, removeAttr, removeNear, removeNearSort, today, step } = button.dataset;
  if (button === el.filterToggle) toggleFilterPanel();
  else if (today !== undefined) setRange(state.period, todayISO());
  else if (step !== undefined) stepRange(/** @type {1 | -1} */ (Number(step)));
  else {
    if (removeCategory !== undefined) state.categoriesOn.delete(removeCategory);
    if (removeAttr !== undefined) state.attrsOn.delete(/** @type {Attribute} */ (removeAttr));
    if (removeNear !== undefined) state.near.radius = 0;
    if (removeNearSort !== undefined) state.near.sort = false;
    applyFilters();
  }
}

function bindToolbar() {
  el.dateNav.addEventListener("click", onToolbarClick);
  // Without showPicker the click reaches the invisible date input on top.
  /** @type {HTMLElement} */ (el.dateNav.querySelector(".date-label")).addEventListener("click", (e) => {
    if (state.search) { e.preventDefault(); return; }
    if (!el.dateInput.showPicker) return;
    e.preventDefault();
    try { el.dateInput.showPicker(); } catch { el.dateInput.focus(); }
  });
  el.dateInput.addEventListener("change", () => {
    if (el.dateInput.value) setRange(state.period, el.dateInput.value);
  });
}

/** @param {Event} e */
function onPanelClick(e) {
  const target = /** @type {Element} */ (e.target);
  const clear = /** @type {HTMLElement | null} */ (target.closest("[data-clear]"));
  if (clear) { clearGroup(clear.dataset.clear); return; }
  const { period, near: distance, category, attr } = /** @type {HTMLElement | null} */ (target.closest(".chip"))?.dataset ?? {};
  if (period) setRange(/** @type {import("./lib/dates.js").Period} */ (period), currentRange().from);
  else if (distance) near.toggle(distance);
  else if (category || attr) {
    if (category) {
      const members = (state.groupMembers.get(category) || []).map((c) => c.name);
      toggleCategory(state.categoriesOn, category, state.categoryGroup, members);
    } else if (!state.attrsOn.delete(/** @type {Attribute} */ (attr))) state.attrsOn.add(/** @type {Attribute} */ (attr));
    applyFilters({ scroll: false });
  }
}

// Buttons in the result line and in the empty state, see views/list.js.
const LIST_BUTTONS = {
  backToToday: () => setRange(state.period, todayISO()),
  nearOff: () => clearGroup("near"),
  emptyReset: resetFilters,
  emptyNext: () => {
    const next = nextEventAfterRange();
    if (next) setRange(state.period, next.date);
  }
};

/** @param {Event} e */
function onPlacesClick(e) {
  const button = /** @type {Element} */ (e.target).closest("button");
  if (button?.dataset.near) near.toggle(button.dataset.near);
  if (button?.id !== "placesReset") return;
  setSearch("");
  moveLostFocus(() => choosePlaceType(""), () => el.viewPlaces.querySelector("[data-place-type]"));
}

/** Binds the controls of the filters. */
export function bindFilters() {
  bindSearch();
  bindToolbar();
  el.filterPanel.addEventListener("click", onPanelClick);
  el.viewPlaces.addEventListener("click", onPlacesClick);
  el.viewList.addEventListener("click", (e) => {
    const { id } = /** @type {Element} */ (e.target).closest("button") ?? {};
    if (id && Object.hasOwn(LIST_BUTTONS, id)) LIST_BUTTONS[/** @type {keyof typeof LIST_BUTTONS} */ (id)]();
  });
  document.addEventListener("keydown", (e) => {
    // Escape in a dialog closes only the dialog.
    if (e.key !== "Escape" || el.filterPanel.hidden || document.querySelector("dialog[open]")) return;
    moveLostFocus(() => toggleFilterPanel(false), () => el.filterToggle);
  });
}
