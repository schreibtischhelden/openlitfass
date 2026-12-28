/* openLitfass – entry of the app (index.html): takes the data and starts it
   Plain JavaScript without dependencies and without a build step.

   Data, requested by data.js, written by fetch and build-site (https://docs.openlitfass.org/?page=data-formats):
     data/events.json      events
     data/categories.json  categories with their icons, in the order of the menu
     data/sources.json     sources, for "Source: …" and the page about the site
     data/site.json        instance.json of the instance (name, texts, links)
     data/places.json      places, optional

   lib/ holds logic without DOM, ui/ the controls, views/ the pages. filters.js
   changes what the list shows, router.js shows the view for the address. */
import { addressOf, open } from "./address.js";
import { data, olderCopies } from "./data.js";
import { bindFilters, openSearchFromAddress, refreshSavedView, refreshShownList } from "./filters.js";
import { t } from "./i18n.js";
import { relativeTime } from "./lib/format.js";
import { siteInLanguage, siteUnderRoot } from "./lib/site-path.js";
import { translate } from "./lib/translations.js";
import { bindPaging } from "./paging.js";
import { bindRoute } from "./router.js";
import { bindElements, el, saved, state, todayISO } from "./state.js";
import { syncSavedCount, syncStars, toggleStar } from "./ui/cards.js";
import { bindDateBar, followScroll } from "./ui/date-bar.js";
import { buildFilterPanel, syncFilters } from "./ui/filter-panel.js";
import { buildFilterSheet } from "./ui/filter-sheet.js";
import { focusText } from "./ui/focus.js";
import "./ui/language-menu.js";
import { measureSticky, scrollToNow, updateColumns } from "./ui/layout.js";
import { watchStrip } from "./ui/strip.js";
import { bindReload, showNotice } from "./ui/message.js";
import { bindNavigation } from "./ui/navigation.js";
import { buildNearMenu } from "./ui/near.js";
import { bindThemeToggle } from "./ui/theme.js";
import { buildToolbar, syncToolbar } from "./ui/toolbar.js";
import { renderFooter } from "./views/about.js";
import { bindPlaces } from "./views/places.js";
import { syncPaging } from "./views/detail.js";
import { showStartMessage } from "./views/list.js";
import { bindSettings, syncSettings } from "./views/settings.js";

const REFRESH_MS = 60 * 1000;
const RESIZE_DELAY_MS = 120;
// Shorter waits show nothing, or the message would only flash.
const LOADING_DELAY_MS = 300;

// The way from this page to the root of the site, see lib/site-path.js.
const root = () => document.documentElement.dataset.root || "";

/**
 * @param {PlacesFile} file
 * @param {TranslationsFile} [translations]
 */
function setPlaces({ places, types, holidayDates }, translations) {
  el.navPlaces.hidden = !places?.length;
  if (!places?.length) return;
  state.places = translate(places, translations?.places);
  state.placeById = new Map(state.places.map((place) => [place.id, place]));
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

/**
 * @param {EventsFile} file
 * @param {TranslationsFile} [translations]
 */
function setEvents({ events, generatedAt }, translations) {
  const startOf = (/** @type {CalendarEvent} */ ev) => ev.date + (ev.startTime || "");
  state.generatedAt = generatedAt ? new Date(generatedAt) : null;
  state.events = [...translate(events || [], translations?.events)].sort((a, b) => startOf(a).localeCompare(startOf(b)));
  state.byId = new Map(state.events.map((ev) => [ev.id, ev]));
  // Merged events keep their former ids: old links and stars stay valid.
  for (const ev of state.events) {
    for (const id of ev.aliases || []) if (!state.byId.has(id)) state.aliasOf.set(id, ev.id);
  }
  saved.rename(state.aliasOf);
}

// Without events the app cannot start, everything else may be missing.
async function loadData() {
  const [events, categories, sources, site, places, translated] = await data;
  // Without them the content stays in the language of the instance.
  const translations = translated.status === "fulfilled" ? translated.value ?? undefined : undefined;
  // 404: the instance has none. Otherwise the entry in the navigation stays and
  // leads to a message.
  state.placesFailed = places.status === "rejected" && places.reason.cause !== 404;
  if (!state.placesFailed) setPlaces(places.status === "fulfilled" ? places.value : {}, translations);
  if (site.status === "fulfilled") state.site = siteUnderRoot(siteInLanguage(site.value || {}, document.documentElement.lang), root(), document.documentElement.dataset.feeds);
  if (sources.status === "fulfilled") state.sources = new Map((sources.value.sources || []).map((/** @type {SourceInfo} */ s) => [s.name, s]));
  if (categories.status === "fulfilled") setCategories(categories.value.categories || []);
  else console.warn("categories.json is missing, the category menu stays empty", categories.reason);
  if (events.status === "rejected") throw events.reason;
  setEvents(events.value, translations);
}

function bindList() {
  // An event opened from here: "back" may use the history.
  const noteOpened = (/** @type {Element} */ target) => {
    if (!target.closest(".event-card, .long-strip__item")) return;
    state.cameFromList = true;
    state.openedFromStrip = Boolean(target.closest(".long-strip__item"));
  };
  el.longStrip.addEventListener("click", (e) => noteOpened(/** @type {Element} */ (e.target)));
  el.groups.addEventListener("click", (e) => {
    const target = /** @type {Element} */ (e.target);
    const star = /** @type {HTMLElement | null} */ (target.closest("[data-star]"));
    if (star) toggleStar(star);
    else noteOpened(target);
  });
  // "Events" in the navigation starts over with today and the current
  // time, also when the list is already open.
  /** @type {HTMLElement} */ (document.querySelector('.app-nav__item[data-view="list"]')).addEventListener("click", (e) => {
    e.preventDefault();
    state.openedId = "";
    open(addressOf("events"));
    scrollToNow();
  });
}

// "#main" and "#appNav" are no addresses of a view, so the skip links must not
// change it.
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
      refreshShownList();
      updateColumns();
      measureSticky();
    }, RESIZE_DELAY_MS);
  });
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

// Without prerendered events the page would stay blank.
function announceLoading() {
  return setTimeout(() => {
    if (!el.groups.childElementCount) showStartMessage({ title: t("list.loading") });
  }, LOADING_DELAY_MS);
}

// The network failed or was too slow, and sw.js had an older copy.
function showAge() {
  if (!olderCopies.has("data/events.json")) return;
  const text = state.generatedAt ? t("list.olderCopy", { when: relativeTime(state.generatedAt) }) : t("list.olderCopyUndated");
  showNotice(el.copyNotice, text, t("common.retry"));
}

async function start() {
  const loading = announceLoading();
  try {
    await loadData();
  } finally {
    clearTimeout(loading);
  }
  buildToolbar();
  buildNearMenu();
  buildFilterPanel();
  buildFilterSheet();
  syncFilters();
  renderFooter();
  syncSavedCount();
  bindThemeToggle(syncSettings);
  bindSettings();
  bindPlaces();
  bindFilters();
  bindPaging();
  bindList();
  bindWindow();
  bindSkipLinks();
  bindDateBar();
  watchStrip();
  bindNavigation(followScroll);
  bindRoute();
  showAge();
  openSearchFromAddress();
  keepCurrent();
}

function registerWorker() {
  if (!window.isSecureContext || !("serviceWorker" in navigator)) return;
  window.addEventListener("load", () => {
    navigator.serviceWorker.register(`${root()}sw.js`).catch((err) => console.warn("Service Worker:", err));
  });
}

bindElements();
bindReload();
registerWorker();
start().catch((err) => {
  console.error(err);
  // Still empty: it is built after the events have loaded.
  el.toolbar.hidden = true;
  showStartMessage({
    title: t("common.loadError"),
    hint: navigator.onLine ? t("common.loadErrorHint") : t("common.loadErrorOffline"),
    action: { label: t("common.retry"), isReload: true }
  });
});
