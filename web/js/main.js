/* openLitfass – entry of the app (index.html): loads the data and starts it
   Plain JavaScript without dependencies and without a build step.

   Data, written by fetch and build-site (https://docs.openlitfass.org/?page=data-formats):
     data/events.json      events
     data/categories.json  categories with their icons, in the order of the menu
     data/sources.json     sources, for "Quelle: …" and the page "Über"
     data/site.json        instance.json of the instance (name, texts, links)
     data/places.json      places, optional

   lib/ holds logic without DOM, ui/ the controls, views/ the pages. filters.js
   changes what the list shows, router.js shows the view for the address. */
import { bindFilters, refreshShownList } from "./filters.js";
import { t } from "./i18n.js";
import { subscribeOptions } from "./lib/feeds.js";
import { escapeHtml } from "./lib/html.js";
import { bindPaging } from "./paging.js";
import { route } from "./router.js";
import { $, bindElements, el, feeds, saved, state, todayISO } from "./state.js";
import { syncSavedCount, toggleStar, updateLongStrip } from "./ui/cards.js";
import { buildFilterPanel, syncFilters } from "./ui/filter-panel.js";
import { focusText } from "./ui/focus.js";
import { measureSticky, scrollToNow, updateColumns } from "./ui/layout.js";
import { buildNearMenu } from "./ui/near.js";
import { openSubscribe } from "./ui/share.js";
import { bindThemeToggle } from "./ui/theme.js";
import { buildToolbar, syncToolbar } from "./ui/toolbar.js";
import { renderFooter } from "./views/about.js";
import { bindPlaces } from "./views/places.js";
import { bindSettings } from "./views/settings.js";

const REFRESH_MS = 60 * 1000;
const RESIZE_DELAY_MS = 120;

async function getJSON(path) {
  const res = await fetch(path);
  if (!res.ok) throw new Error(`${path}: ${res.status}`);
  return res.json();
}

function setPlaces({ places, types, holidayDates }) {
  if (!places?.length) return;
  state.places = places;
  state.placeById = new Map(places.map((place) => [place.id, place]));
  state.placeTypes = types || [];
  state.placeTypeIcons = new Map(state.placeTypes.map((type) => [type.name, type.icon]));
  state.holidays = new Set(holidayDates || []);
  el.navPlaces.hidden = false;
}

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

function setEvents({ events, generatedAt }) {
  const startOf = (ev) => ev.date + (ev.startTime || "");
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
  const [events, categories, sources, site, places] = await Promise.allSettled([
    getJSON("data/events.json"),
    getJSON("data/categories.json"),
    getJSON("data/sources.json"),
    getJSON("data/site.json"),
    getJSON("data/places.json")
  ]);
  if (places.status === "fulfilled") setPlaces(places.value);
  if (site.status === "fulfilled") state.site = site.value || {};
  if (sources.status === "fulfilled") state.sources = new Map((sources.value.sources || []).map((s) => [s.name, s]));
  if (categories.status === "fulfilled") setCategories(categories.value.categories || []);
  else console.warn("categories.json is missing, the category menu stays empty", categories.reason);
  if (events.status === "rejected") throw events.reason;
  setEvents(events.value);
}

function bindSubscribe() {
  const button = $("subscribeBtn");
  if (!button) return; // build-site leaves it out without feeds
  button.closest(".fp-group").hidden = !feeds();
  button.addEventListener("click", () => openSubscribe(subscribeOptions(feeds(), state.categoriesOn, t("subscribe.all"))));
}

function bindList() {
  el.groups.addEventListener("click", (e) => {
    const star = e.target.closest("[data-star]");
    if (star) toggleStar(star);
    else if (e.target.closest(".event-card")) state.cameFromList = true;
  });
  // "Termine" in the bottom navigation starts over with today and the current
  // time, also when the list is already open.
  document.querySelector('.bottom-nav__item[data-view="list"]').addEventListener("click", (e) => {
    e.preventDefault();
    state.period = "tag";
    state.anchor = "";
    state.openedId = "";
    if (location.hash) history.pushState(null, "", location.pathname + location.search);
    route();
    scrollToNow();
  });
}

// "#main" is no address of a view, so the skip link must not change the hash.
function bindSkipLink() {
  document.querySelector(".skip-link").addEventListener("click", (e) => {
    e.preventDefault();
    focusText(el.main);
  });
}

function bindWindow() {
  let resizeTimer = 0;
  window.addEventListener("resize", () => {
    clearTimeout(resizeTimer);
    resizeTimer = setTimeout(() => {
      updateColumns();
      measureSticky();
      updateLongStrip();
    }, RESIZE_DELAY_MS);
  });
  let frame = 0;
  window.addEventListener("scroll", () => {
    if (frame) return;
    frame = requestAnimationFrame(() => {
      frame = 0;
      updateLongStrip();
    });
  }, { passive: true });
  window.addEventListener("hashchange", route);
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
  bindThemeToggle();
  bindSettings();
  bindPlaces();
  bindFilters();
  bindPaging();
  bindList();
  bindWindow();
  bindSkipLink();
  route();
  keepCurrent();
}

function registerWorker() {
  if (!("serviceWorker" in navigator) || (location.protocol !== "https:" && location.hostname !== "localhost")) return;
  window.addEventListener("load", () => {
    navigator.serviceWorker.register("sw.js").catch((err) => console.warn("Service Worker:", err));
  });
}

bindElements();
registerWorker();
start().catch((err) => {
  console.error(err);
  el.empty.hidden = false;
  el.empty.innerHTML = `<strong>${escapeHtml(t("common.loadError"))}</strong>`;
});
