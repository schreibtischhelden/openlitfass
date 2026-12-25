/* openLitfass – changing the filters, the search and the period
   Everything that changes what the list shows, and the controls for it. */
import { t } from "./i18n.js";
import { isCommand } from "./lib/commands.js";
import { DEFAULT_DAYS, dayCount, editRange, isDay, periodRange, periodStart, stepDay } from "./lib/dates.js";
import { toggleCategory } from "./lib/filter.js";
import { periodHash } from "./lib/route.js";
import { debounce } from "./lib/search.js";
import { $, currentRange, el, nextEventAfterRange, state, todayISO } from "./state.js";
import { chosenCategories, COMMAND_PERIODS, commandSuggestions, runCommand } from "./ui/command-suggestions.js";
import { eventSuggestions } from "./ui/event-suggestions.js";
import { syncFilters, unfold } from "./ui/filter-panel.js";
import { closeFilterSheet, openFilterSheet } from "./ui/filter-sheet.js";
import { moveLostFocus } from "./ui/focus.js";
import { measureSticky, scrollToNow } from "./ui/layout.js";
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

/** Brings the list (also to the width of the window) or the places up to date, if one is the current view. */
export function refreshShownList() {
  if (state.view === "places") refreshPlaces();
  if (isListView() && !searchRedraw.pending()) moveLostFocus(refreshList, listStart);
}

/** Draws "Gemerkt" again after the saved list changed elsewhere, if it is the current view. */
export function refreshSavedView() {
  if (state.view === "saved") moveLostFocus(redrawList, listStart);
}

const activeFilterButtons = () => /** @type {HTMLElement[]} */ ([...el.activeFilters.querySelectorAll("button")]);

// Where the focus goes on when the control used is gone afterwards. Looked up
// before the change: then the control is still in its place.
/**
 * @param {Element} control
 * @returns {() => HTMLElement | null}
 */
function successorOf(control) {
  // A chosen filter above the list: the one that took its place.
  const position = activeFilterButtons().indexOf(/** @type {HTMLElement} */ (control));
  if (position >= 0) {
    return () => {
      const left = activeFilterButtons();
      if (left.length) return left[position] ?? left[left.length - 1];
      // Hidden where the sidebar is.
      return el.filterToggle.getClientRects().length > 0 ? el.filterToggle : listStart();
    };
  }
  // "Früher" and "zurück zu heute" end at today, where only "Später" goes on.
  if (el.dateNav.contains(control)) return () => el.dateNav.querySelector('[data-step="1"]');
  // "Zurücksetzen" of the panel: its first choice.
  if (control.closest(".filter-sheet, .filter-sidebar")) return () => el.filterPanel.querySelector(".chip");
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
 * @param {number} [days] Length of a free period; without it as before.
 */
export function setRange(period, day, days = state.days) {
  const today = todayISO();
  const first = periodStart(period, today);
  const wanted = periodStart(period, day);
  const start = wanted < first ? first : wanted;
  const isDefault = period === "tag" && start === today;
  state.period = period;
  state.days = days;
  if (period === "zeitraum") state.freeFrom = start;
  // Today is kept as "", or yesterday would still count as today after midnight.
  state.anchor = isDefault ? "" : start;
  history.replaceState(null, "", isDefault ? location.pathname + location.search : `#${periodHash(period, start, days)}`);
  redraw(() => {
    syncToolbar();
    // The date fields of a free period make the date bar taller.
    measureSticky();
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
export function stepRange(dir) { setRange(state.period, stepDay(state.period, currentRange(), dir, state.days)); }

// The field searches the events, or the places on their pages. Each keeps its
// own text; the labels for the events are those of index.html.
const typed = { events: "", places: "" };
const eventsLabels = { placeholder: "", name: "" };
let searched = /** @type {keyof typeof typed} */ ("events");

// A command is no search text: while it is typed, nothing is searched for.
/** @param {import("./lib/search.js").SearchField} [field] Of the events. */
function takeSearch(field = "") {
  const text = el.searchInput.value;
  const query = isCommand(text) ? "" : text.trim();
  typed[searched] = text;
  if (searched === "places") state.placeSearch = query;
  else Object.assign(state, { search: query, searchField: field });
  el.searchClear.hidden = !text.trim();
}

/**
 * @param {string} text
 * @param {import("./lib/search.js").SearchField} [field]
 */
function setSearch(text, field) {
  el.searchInput.value = text;
  takeSearch(field);
}

/** Turns the search field to what the current view shows. */
export function syncSearchTarget() {
  const next = state.view === "places" || state.view === "place" ? "places" : "events";
  if (next === searched) return;
  searched = next;
  const isPlaces = searched === "places";
  el.searchInput.placeholder = isPlaces ? t("search.placesPlaceholder") : eventsLabels.placeholder;
  el.searchInput.setAttribute("aria-label", isPlaces ? t("search.placesLabel") : eventsLabels.name);
  setSearch(typed[searched], state.searchField);
}

/** Empties the search for events and that for places. */
function clearSearches() {
  Object.assign(typed, { events: "", places: "" });
  Object.assign(state, { search: "", searchField: "", placeSearch: "" });
  setSearch("");
}

function redrawSearch() {
  searchRedraw.schedule();
  searchRedraw.flush();
}

/** @param {string | undefined} group data-clear of the button; "panel" is everything but the search. */
function clearGroup(group) {
  if (group === "near" || group === "panel") near.clear();
  if (group === "panel") {
    state.categoriesOn.clear();
    state.attrsOn.clear();
  }
  if (group === "search") setSearch("");
  applyFilters();
}

// The button in the header of narrow windows; from 48rem on the field is
// always there (toolbar.css).
function toggleSearch() {
  const isOpen = el.searchBar.classList.toggle("is-open");
  el.searchToggle.setAttribute("aria-expanded", String(isOpen));
  if (isOpen) el.searchInput.focus();
  else if (typed.events || typed.places) {
    // Both: without the field nobody sees what the other view is searched for.
    clearSearches();
    redrawSearch();
  }
}

// Typing in another view leads to the list; a suggestion can also be picked
// there from the text of an earlier search.
function openList() {
  if (state.view !== "list") location.hash = "";
}

/** @type {import("./ui/event-suggestions.js").Targets} */
const suggestionTargets = {
  openPlace: (id) => {
    setSearch("");
    showList();
    syncToolbar();
    location.hash = `ort/${encodeURIComponent(id)}`;
  },
  // A filter instead of a search text. One that is on stays on.
  filterCategory: (name) => {
    if (!state.categoriesOn.has(name)) switchCategory(name);
    setSearch("");
    openList();
    applyFilters();
  },
  showHits: (text, field) => {
    setSearch(text, field);
    openList();
    syncToolbar();
    showList();
  }
};

/** @type {Record<Exclude<import("./lib/commands.js").Section, "events">, string>} */
const SECTION_HASHES = { places: "#orte", saved: "#gemerkt", about: "#ueber", settings: "#einstellungen" };

/** @param {string} hash */
function openSection(hash) {
  clearSearches();
  // Again the same address, e.g. to get back up to the settings.
  if (location.hash === hash) window.dispatchEvent(new HashChangeEvent("hashchange"));
  else location.hash = hash;
}

// A command names all filters: those from before are gone. The period stays
// unless it names one, as with a suggested category.
/** @param {import("./lib/commands.js").Filters} filters */
function openEvents({ radius, categories, attributes, period }) {
  clearSearches();
  state.categoriesOn = chosenCategories(categories);
  state.attrsOn = new Set(attributes);
  const { origin } = state.near;
  near.clear();
  openList();
  if (period) setRange(COMMAND_PERIODS[period], todayISO(), period === "week" ? DEFAULT_DAYS : state.days);
  applyFilters();
  if (!radius) return;
  // A position found earlier is still good, else the browser asks for it.
  state.near.origin = origin;
  near.toggle(String(radius));
}

// The search field of the static pages is a form that opens the app with its
// text (templates/layout.html). Set by bindSearch.
/** @type {(text: string) => void} */
let submitSearch = () => {};

/** Searches for the text in the address, as if it had been typed and submitted. */
export function openSearchFromAddress() {
  const address = new URL(location.href);
  const text = address.searchParams.get("suche")?.trim();
  if (text === undefined) return;
  // Only once: the address of a view does not name the search.
  address.searchParams.delete("suche");
  history.replaceState(null, "", address);
  if (!text) return;
  el.searchBar.classList.add("is-open");
  el.searchToggle.setAttribute("aria-expanded", "true");
  submitSearch(text);
}

function bindSearch() {
  eventsLabels.placeholder = el.searchInput.placeholder;
  eventsLabels.name = el.searchInput.getAttribute("aria-label") ?? "";
  /** @type {import("./ui/command-suggestions.js").CommandTargets} */
  const commandTargets = {
    type: (text) => {
      setSearch(text);
      suggestions.update();
    },
    run: (section, filters) => {
      if (section === "events") openEvents(filters);
      else openSection(SECTION_HASHES[section]);
    }
  };
  const suggestions = new Suggest(el.searchInput, $("searchSuggest"), {
    source: (text) => {
      if (isCommand(text)) return commandSuggestions(text, commandTargets);
      return searched === "events" ? eventSuggestions(text, suggestionTargets) : [];
    },
    hint: $("searchHint"),
    onSubmit: () => searchRedraw.flush(),
    onEnter: (text) => (isCommand(text) ? runCommand(text, commandTargets) : [])
  });
  submitSearch = (text) => {
    if (isCommand(text)) {
      setSearch(text);
      runCommand(text, commandTargets);
    } else suggestionTargets.showHits(text, "");
  };
  el.searchToggle.addEventListener("click", toggleSearch);
  // Typed before the app was ready: searched for, with suggestions as well.
  setSearch(el.searchInput.value);
  suggestions.update();
  el.searchInput.addEventListener("input", () => {
    const wasSearched = searched === "places" ? state.placeSearch : state.search;
    takeSearch();
    const hasCommand = isCommand(el.searchInput.value);
    if (wasSearched || !hasCommand) searchRedraw.schedule();
    if (el.searchClear.hidden || hasCommand) searchRedraw.flush(); // no search text any more
    else if (searched === "places") {
      if (state.view === "place") location.hash = "orte";
    } else openList();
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
  const { today, step } = button.dataset;
  if (button === el.filterToggle) openFilterSheet();
  else if (today !== undefined) setRange(state.period, todayISO());
  else if (step !== undefined) stepRange(/** @type {1 | -1} */ (Number(step)));
}

/** @param {Event} e */
function onActiveFilterClick(e) {
  const button = /** @type {Element} */ (e.target).closest("button");
  if (!button) return;
  const { removeCategory, removeAttr, removeNear, removeNearSort } = button.dataset;
  if (removeCategory !== undefined) state.categoriesOn.delete(removeCategory);
  if (removeAttr !== undefined) state.attrsOn.delete(/** @type {Attribute} */ (removeAttr));
  if (removeNear !== undefined) state.near.radius = 0;
  if (removeNearSort !== undefined) state.near.sort = false;
  applyFilters({ scroll: false });
}

// The free period comes back as it was last chosen; the first time it is today
// and the days after it.
function onPeriodChange() {
  const chosen = /** @type {HTMLInputElement} */ (el.periodSwitch.querySelector('[name="period"]:checked'));
  const period = /** @type {import("./lib/dates.js").Period} */ (chosen.value);
  if (period !== "zeitraum") {
    setRange(period, currentRange().from);
    return;
  }
  const { from, to } = periodRange(period, state.freeFrom, todayISO(), state.days);
  setRange(period, from, dayCount(from, to));
}

// A date that is typed changes with every digit, so a day that would need a
// correction waits until the field is left or Enter is pressed. Then the field
// shows what is listed.
/**
 * @param {HTMLInputElement} input
 * @param {boolean} isDone Whether the typing is over.
 */
function onDateField(input, isDone) {
  const field = input === el.periodFrom ? "from" : "to";
  const range = currentRange();
  const { value } = input;
  if (isDay(value)) {
    const next = editRange(field, value, range, todayISO());
    const isWanted = isDone || next[field] === value;
    if (isWanted && (next.from !== range.from || next.to !== range.to)) {
      setRange("zeitraum", next.from, dayCount(next.from, next.to));
      return;
    }
  }
  if (isDone) syncToolbar();
}

/** @param {Event} e */
function onPeriodEvent(e) {
  const { target, type } = e;
  if (target === el.periodFrom || target === el.periodTo) {
    if (type === "keydown" && /** @type {KeyboardEvent} */ (e).key !== "Enter") return;
    onDateField(/** @type {HTMLInputElement} */ (target), type !== "change");
  } else if (type === "change") onPeriodChange();
}

function bindToolbar() {
  el.dateNav.addEventListener("click", onToolbarClick);
  for (const type of ["change", "focusout", "keydown"]) el.periodSwitch.addEventListener(type, onPeriodEvent);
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

/** @param {string} name */
function switchCategory(name) {
  const members = (state.groupMembers.get(name) || []).map((c) => c.name);
  toggleCategory(state.categoriesOn, name, state.categoryGroup, members);
}

/** @param {Event} e */
function onPanelClick(e) {
  const button = /** @type {Element} */ (e.target).closest("button");
  if (!button) {
    // The dialog itself is only hit outside its content.
    if (e.target === el.filterSheet) closeFilterSheet();
    return;
  }
  const { clear, close, show, near: distance, category, attr } = button.dataset;
  if (clear) clearGroup(clear);
  else if (close !== undefined) closeFilterSheet();
  else if (show !== undefined) {
    closeFilterSheet();
    scrollToNow();
  } else if (button.hasAttribute("aria-expanded")) unfold(button);
  else if (distance) near.toggle(distance);
  else if (category || attr) {
    if (category) switchCategory(category);
    else if (!state.attrsOn.delete(/** @type {Attribute} */ (attr))) state.attrsOn.add(/** @type {Attribute} */ (attr));
    applyFilters({ scroll: false });
  }
}

// The text also stays with the events, for the way back.
function searchPlaces() {
  typed.places = el.searchInput.value;
  state.placeType = "";
  location.hash = "orte";
}

// Buttons in the result line (views/list.js) and in the message without
// events (views/empty-list.js).
const LIST_BUTTONS = {
  backToToday: () => setRange(state.period, todayISO()),
  nearOff: () => clearGroup("near"),
  emptyReset: () => clearGroup("panel"),
  emptySearch: () => clearGroup("search"),
  emptyPlaces: searchPlaces,
  emptyToday: () => setRange(state.period, todayISO()),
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
  el.filterSheet.addEventListener("click", onPanelClick);
  el.filterSidebar.addEventListener("click", onPanelClick);
  el.activeFilters.addEventListener("click", onActiveFilterClick);
  el.viewPlaces.addEventListener("click", onPlacesClick);
  el.viewList.addEventListener("click", (e) => {
    const { id } = /** @type {Element} */ (e.target).closest("button") ?? {};
    if (id && Object.hasOwn(LIST_BUTTONS, id)) LIST_BUTTONS[/** @type {keyof typeof LIST_BUTTONS} */ (id)]();
  });
}
