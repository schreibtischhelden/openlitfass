/* openLitfass – entry of the app (index.html): takes the data and starts it
   Plain JavaScript without dependencies and without a build step.

   Data, requested by data.js, written by fetch and build-site (https://docs.openlitfass.org/?page=data-formats):
     data/events.json      events
     data/categories.json  categories with their icons, in the order of the menu
     data/sources.json     sources, for "Quelle: …" and the page "Über"
     data/site.json        instance.json of the instance (name, texts, links)
     data/places.json      places, optional

   lib/ holds logic without DOM, ui/ the controls, views/ the pages. filters.js
   changes what the list shows, router.js shows the view for the address. */
import { data } from "./data.js";
import { bindFilters, refreshSavedView, refreshShownList } from "./filters.js";
import { t } from "./i18n.js";
import { subscribeOptions } from "./lib/feeds.js";
import { html, setHtml } from "./lib/html.js";
import { siteUnderRoot } from "./lib/site-path.js";
import { bindPaging } from "./paging.js";
import { route } from "./router.js";
import { $, bindElements, el, feeds, saved, state, todayISO } from "./state.js";
import { syncSavedCount, syncStars, toggleStar } from "./ui/cards.js";
import { buildFilterPanel, syncFilters } from "./ui/filter-panel.js";
import { focusText } from "./ui/focus.js";
import { measureSticky, scrollToNow, updateColumns } from "./ui/layout.js";
import { bindLanguageLinks } from "./ui/languages.js";
import { bindNavigation } from "./ui/navigation.js";
import { buildNearMenu } from "./ui/near.js";
import { openSubscribe } from "./ui/share.js";
import { bindThemeToggle } from "./ui/theme.js";
import { buildToolbar, syncToolbar } from "./ui/toolbar.js";
import { renderFooter } from "./views/about.js";
import { bindPlaces } from "./views/places.js";
import { syncPaging } from "./views/detail.js";
import { bindSettings, showSaved, syncSettings } from "./views/settings.js";

const REFRESH_MS = 60 * 1000;
const RESIZE_DELAY_MS = 120;

// "" or "../" on a page below a language directory, see lib/site-path.js.
const root = () => document.documentElement.dataset.root || "";

/** @param {PlacesFile} file */
function setPlaces({ places, types, holidayDates }) {
  el.navPlaces.hidden = !places?.length;
  if (!places?.length) return;
  state.places = places;
  state.placeById = new Map(places.map((place) => [place.id, place]));
  state.placeTypes = types || [];
  state.placeTypeIcons = new Map(state.placeTypes.map((type) => [type.name, type.icon]));
  state.holidays = new Set(holidayDates || []);
}

/** @param {Category[]} categories */
function setCategories(categories) {
  state.categories = categories;
  state.categoryIcons = new Map(categories.map((c) => [c.name, c.icon]));
  for (const category of categories) {
    if (!category.group) continue;
    state.categoryGroup.set(category.name, category.group);
    const members = state.groupMembers.get(category.group);
    if (members) members.push(category);
    else state.groupMembers.set(category.group, [category]);
  }
}

/** @param {EventsFile} file */
function setEvents({ events, generatedAt }) {
  const startOf = (/** @type {CalendarEvent} */ ev) => ev.date + (ev.startTime || "");
  state.generatedAt = generatedAt ? new Date(generatedAt) : null;
  state.events = [...(events || [])].sort((a, b) => startOf(a).localeCompare(startOf(b)));
  state.byId = new Map(state.events.map((ev) => [ev.id, ev]));
  // Merged events keep their former ids: old links and stars stay valid.
  for (const ev of state.events) {
    for (const id of ev.aliases || []) if (!state.byId.has(id)) state.aliasOf.set(id, ev.id);
  }
  saved.rename(state.aliasOf);
}

// Without events the app cannot start, everything else may be missing.
async function loadData() {
  const [events, categories, sources, site, places] = await data;
  setPlaces(places.status === "fulfilled" ? places.value : {});
  if (site.status === "fulfilled") state.site = siteUnderRoot(site.value || {}, root());
  if (sources.status === "fulfilled") state.sources = new Map((sources.value.sources || []).map((/** @type {SourceInfo} */ s) => [s.name, s]));
  if (categories.status === "fulfilled") setCategories(categories.value.categories || []);
  else console.warn("categories.json is missing, the category menu stays empty", categories.reason);
  if (events.status === "rejected") throw events.reason;
  setEvents(events.value);
}

function bindSubscribe() {
  const button = $("subscribeBtn");
  if (!button) return; // build-site leaves it out without feeds
  /** @type {HTMLElement} */ (button.closest(".fp-group")).hidden = !feeds();
  button.addEventListener("click", () => openSubscribe(subscribeOptions(feeds(), state.categoriesOn, t("subscribe.all"))));
}

function bindList() {
  el.groups.addEventListener("click", (e) => {
    const target = /** @type {Element} */ (e.target);
    const star = /** @type {HTMLElement | null} */ (target.closest("[data-star]"));
    if (star) toggleStar(star);
    else if (target.closest(".event-card")) state.cameFromList = true;
  });
  // "Termine" in the navigation starts over with today and the current
  // time, also when the list is already open.
  /** @type {HTMLElement} */ (document.querySelector('.app-nav__item[data-view="list"]')).addEventListener("click", (e) => {
    e.preventDefault();
    state.period = "tag";
    state.anchor = "";
    state.openedId = "";
    if (location.hash) history.pushState(null, "", location.pathname + location.search);
    route();
    scrollToNow();
  });
}

// "#main" and "#appNav" are no addresses of a view, so the skip links must not
// change the hash.
function bindSkipLinks() {
  const [toContent, toNavigation] = /** @type {NodeListOf<HTMLElement>} */ (document.querySelectorAll(".skip-link"));
  toContent.addEventListener("click", (e) => {
    e.preventDefault();
    focusText(el.main);
  });
  toNavigation.addEventListener("click", (e) => {
    e.preventDefault();
    el.navItems[0].focus();
  });
}

// Another tab or the installed app has changed the saved list. A key of null
// means that the whole storage was emptied.
/** @param {StorageEvent} e */
function onStorage(e) {
  if (e.key !== null && e.key !== saved.key) return;
  saved.reload();
  syncSavedCount();
  syncStars();
  refreshSavedView();
  const ev = state.view === "detail" ? state.byId.get(state.detailId) : undefined;
  if (ev) syncPaging(ev);
}

function bindWindow() {
  let resizeTimer = 0;
  window.addEventListener("resize", () => {
    clearTimeout(resizeTimer);
    resizeTimer = setTimeout(() => {
      updateColumns();
      measureSticky();
    }, RESIZE_DELAY_MS);
  });
  window.addEventListener("hashchange", route);
  window.addEventListener("storage", onStorage);
}

// Keeps the time status of the cards up to date. After midnight the toolbar
// follows the new day, whenever the instance was built.
function keepCurrent() {
  let shownDay = todayISO();
  const refresh = () => {
    const today = todayISO();
    if (today !== shownDay) {
      shownDay = today;
      syncToolbar();
    }
    if (!document.hidden) refreshShownList();
  };
  setInterval(refresh, REFRESH_MS);
  document.addEventListener("visibilitychange", refresh);
}

async function start() {
  await loadData();
  buildToolbar();
  buildNearMenu();
  buildFilterPanel();
  syncFilters();
  renderFooter();
  syncSavedCount();
  bindSubscribe();
  bindThemeToggle(syncSettings);
  bindLanguageLinks(showSaved);
  bindSettings();
  bindPlaces();
  bindFilters();
  bindPaging();
  bindList();
  bindWindow();
  bindSkipLinks();
  bindNavigation();
  route();
  keepCurrent();
}

function registerWorker() {
  if (!window.isSecureContext || !("serviceWorker" in navigator)) return;
  window.addEventListener("load", () => {
    navigator.serviceWorker.register(`${root()}sw.js`).catch((err) => console.warn("Service Worker:", err));
  });
}

bindElements();
registerWorker();
start().catch((err) => {
  console.error(err);
  el.empty.hidden = false;
  setHtml(el.empty, html`<strong>${t("common.loadError")}</strong>`);
});
