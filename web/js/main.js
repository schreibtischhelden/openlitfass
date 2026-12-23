/* ---------------------------------------------------------
 openLitfass – Frontend-Logik
 Vanilla JS, keine Abhängigkeiten, keine Build-Pipeline.

 Daten (alle von fetch / build-site erzeugt, siehe https://docs.openlitfass.org/?page=data-formats):
   data/events.json      Termine
   data/categories.json  Kategorie -> Piktogramm (Reihenfolge = Menü)
   data/sources.json     Quellen für "Quelle: …" und die Über-Seite
   data/site.json        instance.json der Instanz (Name, Texte, Links)

 Ansichten (Hash-Routing, damit Links teilbar sind):
   #            Liste
   #gemerkt     gemerkte Termine
   #ueber       Über-Seite
   #<event-id>  Detailansicht eines Termins
--------------------------------------------------------- */
import { t } from "./i18n.js";
import { ICON, svg } from "./icons.js";
import { iso, longRunning, minutes, minutesOfDay, periodRange, periodStart, stepDay, timeState, zonedNow } from "./lib/dates.js";
import { RADII_KM, distanceKm, eventCoords, validCoords } from "./lib/distance.js";
import { eventIcsPath, placeFeedPath, subscribeOptions } from "./lib/feeds.js";
import { ATTRIBUTES, filterEvents, filterNear, toggleCategory } from "./lib/filter.js";
import { dateText, dayHeading, distanceText, hoursText, longDate, priceText, rangeText, relativeTime, sizeText, timeText } from "./lib/format.js";
import { hoursRuleOn, hoursStatus } from "./lib/hours.js";
import { escapeHtml, highlight, isExternal, linkify, safeUrl } from "./lib/html.js";
import { mountImages } from "./ui/image.js";
import { mountMaps } from "./ui/map.js";
import { debounce, suggest, suggestionIndex } from "./lib/search.js";
import { settings } from "./device-settings.js";

// ---- Projekt ----
// Die Software selbst, unabhängig von der Instanz: Ziel für "Erstellt mit
// openLitfass" und für Fehlermeldungen zur Software auf der Über-Seite.
const CORE_HOMEPAGE = "https://openlitfass.org";
const CORE_ISSUES_URL = "https://github.com/schreibtischhelden/openlitfass/issues";

const ATTRS = [
  { key: "free", label: t("attribute.free"), icon: ICON.free },
  { key: "family", label: t("attribute.family"), icon: ICON.family },
  { key: "ticket", label: t("attribute.ticket"), icon: ICON.ticket },
  { key: "registration", label: t("attribute.registration"), icon: ICON.registration }
];
// Zeiträume der Datumsleiste: die Pfeile blättern um genau diese Einheit.
// Eigene Symbole aus einer Familie (Tabler-Stil): derselbe Kalender, die
// Markierung zeigt den Zeitraum - ein Punkt = Tag, zwei Punkte rechts =
// die letzten beiden Wochentage, Doppelpfeil = 7 Tage ab Datum.
const PERIODS = [
  { key: "tag", label: t("period.day"), icon: ICON.periodDay },
  { key: "wochenende", label: t("period.weekend"), icon: ICON.periodWeekend },
  { key: "woche", label: t("period.week"), icon: ICON.periodWeek }
];

// ---- State ----
const state = {
  events: [],
  byId: new Map(),
  aliasOf: new Map(),         // frühere ID -> ID (events.json "aliases")
  generatedAt: null,
  categories: [],
  categoryIcons: new Map(),
  places: [], placeTypes: [], placeById: new Map(), placeTypeIcons: new Map(), holidays: new Set(),
  placeType: "",              // gewählte Ortsart in der Orte-Liste ("" = alle)
  categoryGroup: new Map(),   // Mitglied -> Gruppe (categories.json "group")
  groupMembers: new Map(),    // Gruppe -> [Mitglieder]
  sources: new Map(),
  site: {},
  search: "",
  categoriesOn: new Set(),
  attrsOn: new Set(),
  period: "tag",   // tag | wochenende | woche
  anchor: "",      // erster Tag des gewählten Zeitraums (YYYY-MM-DD); "" = heute
  view: "list",
  cameFromList: false,
  cameFromPlaces: false,
  placeId: "",          // zuletzt geöffnete Ortsseite
  detailId: "",         // Termin in der Detailansicht
  detailFrom: "list",   // Ansicht, aus der die Detailansicht geöffnet wurde
  // "In der Nähe": origin ist der Standort des Geräts, nur im Speicher
  // dieser Seite - nie in der Adresse, im localStorage oder in Anfragen.
  near: { radius: 0, sort: false, origin: null, locating: false, message: "" }
};

const $ = (id) => document.getElementById(id);
const el = {
  header: document.querySelector(".app-header"),
  searchToggle: $("searchToggle"),
  searchBar: $("searchBar"),
  searchInput: $("searchInput"),
  toolbar: $("toolbar"),
  categoryMenu: $("categoryMenu"),
  dateNav: $("dateNav"),
  quickFilters: $("quickFilters"),
  main: $("main"),
  viewList: $("viewList"),
  viewDetail: $("viewDetail"),
  viewAbout: $("viewAbout"),
  viewSettings: $("viewSettings"),
  viewPlaces: $("viewPlaces"),
  viewPlace: $("viewPlace"),
  navPlaces: $("navPlaces"),
  resultCount: $("resultCount"),
  groups: $("eventGroups"),
  empty: $("emptyState"),
  footer: $("siteFooter"),
  savedCount: $("savedCount"),
  toast: $("toast"),
  navItems: document.querySelectorAll(".bottom-nav__item")
};

// ---- Gemerkt (nur lokal im Browser) ----
const SAVED_KEY = "openlitfass:saved:" + location.pathname;
const saved = new Set(readSaved());

function readSaved() {
  try {
    const v = JSON.parse(localStorage.getItem(SAVED_KEY) || "[]");
    return Array.isArray(v) ? v : [];
  } catch (_) {
    return [];
  }
}
function writeSaved() {
  try { localStorage.setItem(SAVED_KEY, JSON.stringify([...saved])); } catch (_) { /* privat/gesperrt: nur für diese Sitzung */ }
}
function toggleSaved(id) {
  if (saved.has(id)) saved.delete(id); else saved.add(id);
  writeSaved();
  updateSavedCount();
}
function updateSavedCount() {
  const n = [...saved].filter((id) => state.byId.has(id)).length;
  el.savedCount.hidden = n === 0;
  el.savedCount.textContent = String(n);
}

// ---- Datum ----
// The events are in the time zone of the instance (instance.json "timezone").
const DEFAULT_TZ = "Europe/Berlin";
function instanceNow() { return zonedNow(state.site.timezone || DEFAULT_TZ); }
function todayISO() { return iso(instanceNow()); }
// The chosen period: { start, from, to }, see periodRange.
function currentRange() { return periodRange(state.period, state.anchor, todayISO()); }

function longStripHtml(evs) {
  return `<ul class="long-strip" aria-label="${t("list.longRunning")}">` + evs.map((ev) => {
    const time = !ev.startTime ? t("time.allDay")
      : ev.endTime ? `${escapeHtml(ev.startTime)}–${escapeHtml(ev.endTime)}` : escapeHtml(ev.startTime);
    const href = `#${encodeURIComponent(ev.id)}`;
    return `<li hidden data-card="${href}"><a class="long-strip__item" href="${href}">` +
      `<span class="long-strip__time">${time}</span>` +
      `<span class="long-strip__title">${escapeHtml(ev.title)}</span></a></li>`;
  }).join("") + `</ul>`;
}

// Ein Eintrag der Leiste erscheint erst, wenn seine Karte unter seinen
// Platz in der Leiste gescrollt ist (#50). Die Karten liegen in derselben
// Reihenfolge wie die Einträge, sichtbar ist also immer ein Anfangsstück -
// deshalb gilt der Platz bei ganz ausgeklappter Leiste.
function updateLongStrip() {
  el.groups.querySelectorAll(".day-sticky").forEach((sticky) => {
    const group = sticky.closest(".day-group");
    const items = [...sticky.querySelectorAll(".long-strip li")];
    items.forEach((li) => { li.hidden = false; });
    const slots = items.map((li) => li.getBoundingClientRect().bottom);
    items.forEach((li, i) => {
      const card = group.querySelector(`.event-card[href="${li.dataset.card}"]`);
      li.hidden = !card || card.getBoundingClientRect().bottom > slots[i];
    });
  });
}

// ---- Zeitraum (Datumsleiste) ----
function rangeLabel() {
  return state.search ? t("period.allDates") : rangeText(state.period, currentRange());
}

// ---- Suche ----

// Der Aufbau der Liste kostet bei vielen Treffern weit mehr als ein
// Tastendruck dauert, deshalb erst in einer Tipppause. 300 ms liegen über
// dem mittleren Tastenabstand am Schreibtisch (rund 240 ms).
const SEARCH_DELAY_MS = 300;
const searchRedraw = debounce(() => {
  syncDateNav();
  renderList();
}, SEARCH_DELAY_MS);

// ---- Laden ----
function getJSON(path) {
  return fetch(path).then((res) => {
    if (!res.ok) throw new Error(`${path}: ${res.status}`);
    return res.json();
  });
}

Promise.allSettled([
  getJSON("data/events.json"),
  getJSON("data/categories.json"),
  getJSON("data/sources.json"),
  getJSON("data/site.json"),
  getJSON("data/places.json")
]).then(([events, cats, sources, site, places]) => {
  // Orte sind optional (Instanz ohne places.json: kein Reiter "Orte").
  if (places.status === "fulfilled" && (places.value.places || []).length) {
    state.placeTypes = places.value.types || [];
    state.places = places.value.places;
    state.placeById = new Map(state.places.map((p) => [p.id, p]));
    state.placeTypeIcons = new Map(state.placeTypes.map((t) => [t.name, t.icon]));
    state.holidays = new Set(places.value.holidayDates || []);
    el.navPlaces.hidden = false;
  }
  if (site.status === "fulfilled") state.site = site.value || {};
  if (sources.status === "fulfilled") {
    (sources.value.sources || []).forEach((s) => { state.sources.set(s.name, s); });
  }
  if (cats.status === "fulfilled") {
    state.categories = cats.value.categories || [];
    state.categoryIcons = new Map(state.categories.map((c) => [c.name, c.icon]));
    state.categoryGroup = new Map(state.categories.filter((c) => c.group).map((c) => [c.name, c.group]));
    state.groupMembers = new Map();
    for (const c of state.categories) {
      if (!c.group) continue;
      if (!state.groupMembers.has(c.group)) state.groupMembers.set(c.group, []);
      state.groupMembers.get(c.group).push(c);
    }
  } else {
    console.warn("categories.json is missing, the category menu stays empty", cats.reason);
  }

  if (events.status !== "fulfilled") {
    console.error(events.reason);
    showLoadError();
    return;
  }
  state.generatedAt = events.value.generatedAt ? new Date(events.value.generatedAt) : null;
  state.events = (events.value.events || [])
    .slice()
    .sort((a, b) => (a.date + (a.startTime || "")).localeCompare(b.date + (b.startTime || "")));
  state.byId = new Map(state.events.map((ev) => [ev.id, ev]));
  // Frühere IDs zusammengeführter Termine (events.json "aliases"):
  // alte Links öffnen den Termin, gemerkte Sterne ziehen um.
  state.aliasOf = new Map();
  for (const ev of state.events) {
    for (const a of ev.aliases || []) if (!state.byId.has(a)) state.aliasOf.set(a, ev.id);
  }
  let moved = false;
  for (const id of [...saved]) {
    const to = state.aliasOf.get(id);
    if (to) { saved.delete(id); saved.add(to); moved = true; }
  }
  if (moved) writeSaved();

  buildCategoryMenu();
  buildDateNav();
  buildNearMenu();
  buildQuickFilters();
  renderFooter();
  updateSavedCount();
  const subscribeBtn = $("subscribeBtn");
  if (subscribeBtn) {
    subscribeBtn.closest(".fp-group").hidden = !feeds();
    subscribeBtn.addEventListener("click", () => openSubscribe(subscribeOptions(feeds(), state.categoriesOn, t("subscribe.all"))));
  }
  bindEvents();
  route();
  setInterval(refreshTimeStates, 60 * 1000);
  document.addEventListener("visibilitychange", refreshTimeStates);
}).catch((err) => {
  console.error(err);
  showLoadError();
});

function showLoadError() {
  el.empty.hidden = false;
  el.empty.innerHTML = `<strong>${escapeHtml(t("common.loadError"))}</strong>`;
}

// ---- Aufbau ----
// Eine Werkzeugzeile statt mehrerer Filterzeilen:
//   [‹] [Datum 📅] [›] … [gesetzte Filter] [Filter-Knopf]; der Zeitraum
//   (Tag | Wochenende | 7 Tage) steht im Filter-Panel.
// Der Filter-Knopf klappt ein Panel mit Kategorien und Merkmalen auf
// (Chips mit Symbol und Text) - dort ist Platz für weitere Filter.
// Gesetzte Filter erscheinen als kleine Symbole in der Zeile; Antippen
// entfernt einen. Jede Gruppe im Panel hat ihr eigenes "zurücksetzen".
function clearButton(row, label, cls) {
  return `<button type="button" class="${cls}" data-clear="${row}" hidden ` +
    `aria-label="${escapeHtml(label)}" title="${escapeHtml(label)}">${svg(ICON.clear)}</button>`;
}
function resetLink(row, label) {
  return `<button type="button" class="link-btn" data-clear="${row}" hidden>${escapeHtml(label)}</button>`;
}

function filterChip(kind, value, label, icon) {
  return `<button type="button" class="chip" data-${kind}="${escapeHtml(value)}" aria-pressed="false">` +
    `${svg(icon)}<span>${escapeHtml(label)}</span></button>`;
}

// Kategorie-Gruppen (categories.json "group"): Mitglieder stehen in einem
// gemeinsamen Rahmen direkt hinter ihrer Oberkategorie. Die Oberkategorie
// wählt die ganze Gruppe; eine Sparte bei aktiver Gruppe engt darauf ein.
function buildCategoryMenu() {
  const members = state.groupMembers;
  el.categoryMenu.innerHTML = state.categories
    .filter((c) => !c.group || !state.categoryIcons.has(c.group))
    .map((c) => {
      const chip = filterChip("category", c.name, c.name, c.icon);
      const subs = members.get(c.name);
      if (!subs?.length) return chip;
      return `<span class="chip-group" role="group" aria-label="${escapeHtml(c.name)}">${chip}` +
        subs.map((m) => filterChip("category", m.name, m.name, m.icon).replace('class="chip"', 'class="chip chip--sub"')).join("") +
        `</span>`;
    }).join("");
  $("catClearSlot").innerHTML = resetLink("categories", t("common.reset"));
  el.categoryMenu.closest(".fp-group").hidden = state.categories.length === 0;
}

function toggleCategoryFilter(name) {
  toggleCategory(state.categoriesOn, name, state.categoryGroup, (state.groupMembers.get(name) || []).map((m) => m.name));
}

function buildQuickFilters() {
  el.quickFilters.innerHTML = ATTRS.map((a) => filterChip("attr", a.key, a.label, a.icon)).join("");
  $("attrClearSlot").innerHTML = resetLink("quick", t("common.reset"));
  el.searchBar.insertAdjacentHTML("beforeend", clearButton("search", t("search.clear"), "icon-btn search-clear"));
  el.searchClear = el.searchBar.querySelector("[data-clear]");
  el.searchClear.addEventListener("click", () => {
    clearRow("search");
    el.searchInput.focus();
  });
  syncFilterButtons();
}

// ---- In der Nähe ----
// Der Standort wird erst abgefragt, wenn jemand einen Umkreis oder die
// Sortierung antippt. Er bleibt im Speicher dieser Seite; die Entfernungen
// rechnet js/lib/distance.js im Browser aus. Sperrt die Permissions-Policy den
// Standort (eingebettet in eine fremde Seite), gibt es den Filter nicht.
const GEO_OPTIONS = { enableHighAccuracy: false, timeout: 15000, maximumAge: 5 * 60 * 1000 };
let distanceCache = new Map();
let locateSeq = 0;

function geolocationAllowed() {
  const policy = document.permissionsPolicy || document.featurePolicy;
  return !(policy?.allowsFeature && !policy.allowsFeature("geolocation"));
}
function coordsOf(ev) { return eventCoords(ev, state.placeById); }
function distanceTo(ev) {
  const origin = state.near.origin;
  if (!origin) return null;
  if (!distanceCache.has(ev.id)) {
    const c = coordsOf(ev);
    distanceCache.set(ev.id, c ? distanceKm(origin, c) : null);
  }
  return distanceCache.get(ev.id);
}

function buildNearMenu() {
  const group = $("fpNear");
  if (!group) return;
  if (!geolocationAllowed()) { group.hidden = true; return; }
  $("nearMenu").innerHTML = RADII_KM.map((km) => filterChip("near", String(km), t("near.radius", { km }), ICON.near)).join("") +
    filterChip("near", "sort", t("near.sort"), ICON.sort);
  $("nearClearSlot").innerHTML = resetLink("near", t("common.reset"));
  group.hidden = false;
}
function syncNearMenu() {
  const menu = $("nearMenu");
  if (!menu?.firstChild) return;
  const n = state.near;
  menu.querySelectorAll("[data-near]").forEach((b) => {
    const v = b.dataset.near;
    setPressed(b, v === "sort" ? n.sort : Number(v) === n.radius);
    b.disabled = n.locating;
  });
  menu.setAttribute("aria-busy", String(n.locating));
  const clear = $("nearClearSlot").querySelector("[data-clear]");
  if (clear) clear.hidden = !(n.radius || n.sort || n.origin);
  const hint = $("nearHint");
  hint.textContent = n.locating ? t("near.locating") : n.message || t("near.privacy");
  hint.classList.toggle("is-error", Boolean(n.message) && !n.locating);
}
// Zurücksetzen vergisst auch den Standort; beim nächsten Antippen wird
// er neu bestimmt.
function clearNear() {
  locateSeq++;
  Object.assign(state.near, { radius: 0, sort: false, origin: null, locating: false, message: "" });
  distanceCache = new Map();
}
function toggleNear(value) {
  const n = state.near;
  if (n.locating) return;
  const isOn = value === "sort" ? n.sort : Number(value) === n.radius;
  const apply = () => {
    if (value === "sort") n.sort = !isOn;
    else n.radius = isOn ? 0 : Number(value);
    afterFilterChange(false);
  };
  if (n.origin || isOn) apply();
  else locate(apply);
}
function locate(done) {
  const n = state.near;
  n.message = "";
  if (!window.isSecureContext) { n.message = t("near.insecure"); syncNearMenu(); return; }
  if (!navigator.geolocation) { n.message = t("near.unsupported"); syncNearMenu(); return; }
  const seq = ++locateSeq;
  n.locating = true;
  syncNearMenu();
  navigator.geolocation.getCurrentPosition((pos) => {
    if (seq !== locateSeq) return;
    n.locating = false;
    const origin = validCoords(pos.coords.latitude, pos.coords.longitude);
    if (!origin) { n.message = t("near.unavailable"); syncNearMenu(); return; }
    n.origin = origin;
    distanceCache = new Map();
    done();
  }, (err) => {
    if (seq !== locateSeq) return;
    n.locating = false;
    n.message = err && err.code === 1 ? t("near.denied") : err && err.code === 3 ? t("near.timeout") : t("near.unavailable");
    syncNearMenu();
  }, GEO_OPTIONS);
}

// Werkzeugzeile. Das Datum öffnet die native Datumsauswahl des Browsers
// (auf dem Handy das gewohnte Datumsrad).
function buildDateNav() {
  $("periodMenu").innerHTML = PERIODS.map((p) => filterChip("period", p.key, p.label, p.icon)).join("");
  el.dateNav.innerHTML =
    `<button type="button" class="date-step" data-step="-1" aria-label="${t("period.earlier")}" title="${t("period.earlier")}">${svg(ICON.back)}</button>` +
    `<button type="button" class="date-step" data-today aria-label="${t("period.backToToday")}" title="${t("period.backToToday")}">${svg(ICON.calendarToday)}</button>` +
    `<label class="date-label" title="${t("period.pickDate")}"><span class="date-label__text" id="dateText"></span>${svg(ICON.calendar)}` +
    `<input type="date" class="date-input" id="dateInput" aria-label="${t("period.pickDate")}"></label>` +
    `<button type="button" class="date-step" data-step="1" aria-label="${t("period.later")}" title="${t("period.later")}">${svg(ICON.forward)}</button>` +
    `<span class="active-filters" id="activeFilters" aria-label="${t("filter.active")}"></span>` +
    `<button type="button" class="filter-toggle" id="filterToggle" aria-expanded="false" aria-controls="filterPanel" ` +
    `aria-label="${t("filter.label")}" title="${t("filter.label")}">${svg(ICON.filter)}<span class="badge" id="filterCount" hidden></span></button>`;
  el.dateText = $("dateText");
  el.dateInput = $("dateInput");
  el.activeFilters = $("activeFilters");
  el.filterToggle = $("filterToggle");
  el.filterCount = $("filterCount");
}

function syncDateNav() {
  if (!el.dateText) return;
  const today = todayISO();
  const { from: start } = currentRange();
  el.dateText.textContent = rangeLabel();
  el.dateInput.min = today;
  el.dateInput.value = start;
  el.dateNav.classList.toggle("is-searching", Boolean(state.search));
  const prev = el.dateNav.querySelector('[data-step="-1"]');
  prev.disabled = Boolean(state.search) || start <= today;
  el.dateNav.querySelector("[data-today]").disabled = prev.disabled;
  el.dateNav.querySelector('[data-step="1"]').disabled = Boolean(state.search);
  $("periodMenu").querySelectorAll("[data-period]").forEach((b) => { setPressed(b, b.dataset.period === state.period); });
}

// Gesetzte Filter als kleine, entfernbare Symbole in der Werkzeugzeile.
function syncActiveFilters() {
  if (!el.activeFilters) return;
  const items = [];
  state.categoriesOn.forEach((name) => {
    const icon = state.categoryIcons.get(name) || ICON.fallback;
    items.push(`<button type="button" class="active-filter" data-remove-category="${escapeHtml(name)}" ` +
      `title="${escapeHtml(name)} – ${t("common.remove")}" aria-label="${escapeHtml(name)} – ${t("common.remove")}">${svg(icon)}</button>`);
  });
  if (state.near.radius) {
    const label = t("near.radiusLong", { km: state.near.radius });
    items.push(`<button type="button" class="active-filter" data-remove-near ` +
      `title="${escapeHtml(label)} – ${t("common.remove")}" aria-label="${escapeHtml(label)} – ${t("common.remove")}">${svg(ICON.near)}</button>`);
  }
  if (state.near.sort) {
    items.push(`<button type="button" class="active-filter" data-remove-near-sort ` +
      `title="${t("near.sortLong")} – ${t("common.remove")}" aria-label="${t("near.sortLong")} – ${t("common.remove")}">${svg(ICON.sort)}</button>`);
  }
  ATTRS.filter((a) => state.attrsOn.has(a.key)).forEach((a) => {
    items.push(`<button type="button" class="active-filter" data-remove-attr="${a.key}" ` +
      `title="${escapeHtml(a.label)} – ${t("common.remove")}" aria-label="${escapeHtml(a.label)} – ${t("common.remove")}">${svg(a.icon)}</button>`);
  });
  el.activeFilters.innerHTML = items.join("");
  const n = items.length;
  el.filterCount.hidden = n === 0;
  el.filterCount.textContent = String(n);
  el.filterToggle.classList.toggle("has-filters", n > 0);
}

function toggleFilterPanel(open) {
  const panel = $("filterPanel");
  const show = open === undefined ? panel.hidden : open;
  panel.hidden = !show;
  el.filterToggle.setAttribute("aria-expanded", String(show));
  el.filterToggle.classList.toggle("is-active", show);
  measureSticky();
}

// Setzt Zeitraum/Datum und schreibt es in die Adresse (teilbar), ohne
// für jeden Pfeil-Klick einen Verlaufseintrag anzulegen.
function setRange(period, anchor) {
  const today = todayISO();
  state.period = period;
  let a = periodStart(period, anchor || today);
  if (a < periodStart(period, today)) a = periodStart(period, today);
  const isDefault = period === "tag" && a === today;
  // Heute als "" merken, nicht als festes Datum: sonst bleibt nach
  // Mitternacht der Vortag als "heute" stehen.
  state.anchor = isDefault ? "" : a;
  history.replaceState(null, "", isDefault ? location.pathname + location.search : `#${period}/${a}`);
  syncDateNav();
  renderList();
  scrollToNow();
}

function syncFilterButtons() {
  el.categoryMenu.querySelectorAll("[data-category]").forEach((b) => {
    const name = b.dataset.category;
    const implied = !state.categoriesOn.has(name) && state.categoriesOn.has(state.categoryGroup.get(name));
    setPressed(b, state.categoriesOn.has(name) || implied);
    b.classList.toggle("is-implied", implied);
  });
  el.quickFilters.querySelectorAll("[data-attr]").forEach((b) => { setPressed(b, state.attrsOn.has(b.dataset.attr)); });
  const catClear = $("catClearSlot").querySelector("[data-clear]");
  if (catClear) catClear.hidden = state.categoriesOn.size === 0;
  const quickClear = $("attrClearSlot").querySelector("[data-clear]");
  if (quickClear) quickClear.hidden = state.attrsOn.size === 0;
  if (el.searchClear) el.searchClear.hidden = !state.search;
  syncNearMenu();
  syncActiveFilters();
  syncDateNav();
}

function clearRow(row) {
  if (row === "categories") state.categoriesOn.clear();
  if (row === "quick") state.attrsOn.clear();
  if (row === "near") clearNear();
  if (row === "search") {
    state.search = "";
    el.searchInput.value = "";
  }
  afterFilterChange();
}
function setPressed(btn, on) {
  btn.classList.toggle("is-active", on);
  btn.setAttribute("aria-pressed", String(on));
}

function renderFooter() {
  const s = state.site;
  const links = [];
  if (s.imprintUrl) links.push(siteLink(s.imprintUrl, t("about.imprint")));
  if (s.privacyUrl) links.push(siteLink(s.privacyUrl, t("about.privacy")));
  links.push(`<a href="#ueber">${t("about.label")}</a>`);
  links.push(`<a href="#einstellungen">${t("settings.label")}</a>`);
  if (s.version) links.push(`<span class="site-footer__version">openLitfass ${escapeHtml(s.version)}</span>`);
  el.footer.innerHTML = links.join("");
}

// ---- Farbschema ----
// Ohne eigene Wahl folgt die Seite dem System. Der Schalter ist eine
// Abkürzung für die Einstellung "Farbschema" (device-settings.js setzt
// data-theme auf <html>); entspricht die Wahl dem System, wird "system"
// gespeichert, damit die Seite wieder automatisch mitwechselt.
const darkQuery = window.matchMedia ? window.matchMedia("(prefers-color-scheme: dark)") : null;
function isDark() {
  const t = document.documentElement.getAttribute("data-theme");
  return t ? t === "dark" : !!(darkQuery?.matches);
}
function syncThemeToggle() {
  const btn = $("themeToggle");
  if (!btn) return;
  const dark = isDark();
  btn.classList.toggle("is-dark", dark);
  btn.setAttribute("aria-pressed", String(dark));
  btn.title = dark ? t("theme.toLight") : t("theme.toDark");
}
function toggleTheme() {
  const next = isDark() ? "light" : "dark";
  const system = darkQuery?.matches ? "dark" : "light";
  settings.set("theme", next === system ? "system" : next);
  syncThemeToggle();
}

// ---- Suchvorschläge ----
// Beim Tippen (ab 2 Zeichen) schlägt die Suche passende Orte, Typen und
// Termine vor, mit Anzahl der kommenden Termine. Orte umfassen auch die
// einzelnen Wörter der Ortsnamen ("KINO Brotfabrik" -> "Kino",
// "Brotfabrik"), damit man nach Haus oder Art eines Raums suchen kann.
// Ort/Name übernehmen den Text in die Suche, ein Typ setzt den
// Kategorie-Filter. Bedienung als Combobox: Pfeile, Enter, Escape.
const SUGGEST = [
  { key: "place", label: t("search.place"), icon: ICON.pin, max: 4 },
  { key: "type", label: t("search.type"), icon: ICON.fallback, max: 2 },
  { key: "name", label: t("search.name"), icon: ICON.calendar, max: 4 }
];
let suggestItems = [];
let suggestActive = -1;

// Der Index der Namen entsteht beim ersten Vorschlag und bleibt, bis sich
// die Daten oder der Tag ändern (js/search.js).
let suggestCache = null;
function buildSuggestions(query) {
  const today = todayISO();
  if (!suggestCache || suggestCache.events !== state.events || suggestCache.today !== today) {
    suggestCache = { events: state.events, today, index: suggestionIndex(state.events, today) };
  }
  return suggest(suggestCache.index, query, SUGGEST);
}

function renderSuggestions() {
  const list = $("searchSuggest");
  if (!list) return;
  const open = suggestItems.length > 0 && document.activeElement === el.searchInput;
  list.hidden = !open;
  el.searchInput.setAttribute("aria-expanded", String(open));
  if (!open) {
    el.searchInput.removeAttribute("aria-activedescendant");
    return;
  }
  const typeOf = Object.fromEntries(SUGGEST.map((t) => [t.key, t]));
  list.innerHTML = suggestItems.map((s, i) =>
    `<li class="sg-item${i === suggestActive ? " is-active" : ""}" id="sg-${i}" role="option" data-i="${i}" aria-selected="${i === suggestActive}">` +
    svg(typeOf[s.type].icon) +
    `<span class="sg-label">${highlight(s.label, el.searchInput.value)}</span>` +
    `<span class="sg-type">${typeOf[s.type].label}</span>` +
    `<span class="sg-count" aria-label="${t("list.eventCount", { count: s.count })}">${s.count}</span></li>`
  ).join("");
  if (suggestActive >= 0) el.searchInput.setAttribute("aria-activedescendant", `sg-${suggestActive}`);
  else el.searchInput.removeAttribute("aria-activedescendant");
}

function updateSuggestions() {
  suggestItems = buildSuggestions(el.searchInput.value);
  suggestActive = -1;
  renderSuggestions();
}

function closeSuggestions() {
  suggestItems = [];
  suggestActive = -1;
  renderSuggestions();
}

function applySuggestion(s) {
  if (s.type === "type") {
    // Typ = Kategorie: als Filter setzen, Suchtext leeren.
    state.categoriesOn.add(s.label);
    state.search = "";
    el.searchInput.value = "";
    if (el.searchClear) el.searchClear.hidden = true;
    closeSuggestions();
    syncDateNav();
    afterFilterChange();
    return;
  }
  el.searchInput.value = s.label;
  state.search = s.label.toLowerCase();
  if (el.searchClear) el.searchClear.hidden = false;
  closeSuggestions();
  syncDateNav();
  renderList();
}

function bindSuggestions() {
  const list = $("searchSuggest");
  if (!list) return;
  // mousedown statt click: sonst verliert das Feld vorher den Fokus und
  // die Liste schließt sich, bevor der Klick ankommt.
  list.addEventListener("mousedown", (e) => {
    const li = e.target.closest("[data-i]");
    if (!li) return;
    e.preventDefault();
    applySuggestion(suggestItems[Number(li.dataset.i)]);
  });
  el.searchInput.addEventListener("keydown", (e) => {
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      if (!suggestItems.length) { updateSuggestions(); return; }
      e.preventDefault();
      const n = suggestItems.length;
      suggestActive = e.key === "ArrowDown" ? (suggestActive + 1) % n : (suggestActive - 1 + n) % n;
      renderSuggestions();
      const act = $(`sg-${suggestActive}`);
      if (act) act.scrollIntoView({ block: "nearest" });
    } else if (e.key === "Enter") {
      searchRedraw.flush();
      if (suggestActive >= 0 && suggestItems[suggestActive]) {
        e.preventDefault();
        applySuggestion(suggestItems[suggestActive]);
      } else {
        closeSuggestions();
      }
    } else if (e.key === "Escape" && suggestItems.length) {
      e.stopPropagation();
      closeSuggestions();
    }
  });
  el.searchInput.addEventListener("focus", updateSuggestions);
  el.searchInput.addEventListener("blur", () => setTimeout(closeSuggestions, 100));
}

// ---- Interaktion ----
function bindEvents() {
  const themeBtn = $("themeToggle");
  if (themeBtn) themeBtn.addEventListener("click", toggleTheme);
  if (darkQuery?.addEventListener) darkQuery.addEventListener("change", syncThemeToggle);
  syncThemeToggle();
  bindSettings();

  el.searchToggle.addEventListener("click", () => {
    const open = el.searchBar.hidden;
    el.searchBar.hidden = !open;
    el.searchToggle.setAttribute("aria-expanded", String(open));
    if (open) {
      if (state.view !== "list" && state.view !== "saved") location.hash = "";
      el.searchInput.focus();
    } else if (state.search) {
      state.search = "";
      el.searchInput.value = "";
      renderList();
    }
    measureSticky();
  });
  el.searchInput.addEventListener("input", (e) => {
    state.search = e.target.value.trim().toLowerCase();
    if (el.searchClear) el.searchClear.hidden = !state.search;
    // Leeren wirkt sofort, Tippen erst in der Pause.
    searchRedraw.schedule();
    if (!state.search) searchRedraw.flush();
    updateSuggestions();
  });
  bindSuggestions();

  el.dateNav.addEventListener("click", (e) => {
    if (e.target.closest("#filterToggle")) { toggleFilterPanel(); return; }
    const rmCat = e.target.closest("[data-remove-category]");
    if (rmCat) { state.categoriesOn.delete(rmCat.dataset.removeCategory); afterFilterChange(); return; }
    const rmAttr = e.target.closest("[data-remove-attr]");
    if (rmAttr) { state.attrsOn.delete(rmAttr.dataset.removeAttr); afterFilterChange(); return; }
    if (e.target.closest("[data-remove-near]")) { state.near.radius = 0; afterFilterChange(); return; }
    if (e.target.closest("[data-remove-near-sort]")) { state.near.sort = false; afterFilterChange(); return; }
    const toToday = e.target.closest("[data-today]");
    if (toToday && !toToday.disabled) { setRange(state.period, todayISO()); return; }
    const step = e.target.closest("[data-step]");
    if (step && !step.disabled) { stepRange(Number(step.dataset.step)); return; }
  });
  // Klick aufs Datum öffnet den Picker (showPicker, wo vorhanden; sonst
  // reicht der Klick auf das darüberliegende, unsichtbare Datumsfeld).
  el.dateNav.querySelector(".date-label").addEventListener("click", (e) => {
    if (state.search) { e.preventDefault(); return; }
    if (el.dateInput.showPicker) {
      e.preventDefault();
      try { el.dateInput.showPicker(); } catch (_) { el.dateInput.focus(); }
    }
  });
  el.dateInput.addEventListener("change", () => {
    if (el.dateInput.value) setRange(state.period, el.dateInput.value);
  });

  // Filter-Panel: Chips an/aus, "zurücksetzen" je Gruppe.
  $("filterPanel").addEventListener("click", (e) => {
    const clear = e.target.closest("[data-clear]");
    if (clear) { clearRow(clear.dataset.clear); return; }
    const b = e.target.closest(".chip");
    if (!b) return;
    if (b.dataset.period) { setRange(b.dataset.period, currentRange().from); return; }
    if (b.dataset.near) { toggleNear(b.dataset.near); return; }
    if (b.dataset.category) toggleCategoryFilter(b.dataset.category);
    if (b.dataset.attr) toggleIn(state.attrsOn, b.dataset.attr);
    afterFilterChange(false);
  });
  document.addEventListener("keydown", (e) => {
    if (e.key === "Escape" && !$("filterPanel").hidden) toggleFilterPanel(false);
    // Pfeiltasten blättern wie das Wischen: in der Detailansicht durch die
    // Termine, in der Liste durch die Zeiträume. Nicht in Eingabefeldern
    // und nicht in waagerecht scrollbaren Bereichen (Kategorie-Menü).
    if ((e.key === "ArrowLeft" || e.key === "ArrowRight") &&
        !e.altKey && !e.ctrlKey && !e.metaKey && !e.shiftKey &&
        !(e.target instanceof Element &&
          (e.target.closest("input, textarea, select, [contenteditable]") || inHorizontalScroller(e.target, document.body)))) {
      const dir = e.key === "ArrowRight" ? 1 : -1;
      if (state.view === "detail") { e.preventDefault(); showNeighbour(dir); }
      else if (state.view === "list" && canStepRange(dir)) { e.preventDefault(); slideRange(dir); }
    }
  });
  bindSwipe(el.viewDetail, {
    active: () => state.view === "detail" && state.byId.has(state.detailId),
    canGo: (dir) => {
      const n = detailNeighbours(state.byId.get(state.detailId));
      return Boolean(dir > 0 ? n.next : n.prev);
    },
    go: showNeighbour
  });
  bindSwipe(el.viewList, {
    active: () => state.view === "list",
    canGo: canStepRange,
    go: slideRange
  });
  bindZoomState();

  // Klick auf eine Karte merkt sich, dass "Zurück" in die Liste führt
  // (dann history.back() statt Hash-Sprung, damit die Scrollposition bleibt).
  el.groups.addEventListener("click", (e) => {
    const star = e.target.closest("[data-star]");
    if (star) {
      // Nur den Knopf umschalten, nicht neu rendern: in "Gemerkt"
      // verschwindet die Karte so nicht unterm Finger (versehentliches
      // Antippen bleibt umkehrbar), beim nächsten Aufbau ist sie weg.
      const id = star.dataset.star;
      toggleSaved(id);
      const on = saved.has(id);
      star.classList.toggle("is-active", on);
      star.setAttribute("aria-pressed", String(on));
      const ev = state.byId.get(id);
      star.setAttribute("aria-label", `${on ? t("event.unsave") : t("event.save")}${ev ? ": " + ev.title : ""}`);
      star.title = on ? t("event.unsave") : t("event.save");
      return;
    }
    if (e.target.closest(".event-card")) state.cameFromList = true;
  });

  // "Termine" in der unteren Leiste: wie beim Aufruf der Seite zurück auf
  // heute und zur aktuellen Uhrzeit - auch aus der Detailansicht und auch,
  // wenn die Liste schon offen ist.
  document.querySelector('.bottom-nav__item[data-view="list"]').addEventListener("click", (e) => {
    e.preventDefault();
    state.period = "tag";
    state.anchor = "";
    if (location.hash) history.pushState(null, "", location.pathname + location.search);
    route();
    scrollToNow();
  });

  window.addEventListener("hashchange", route);
  let resizeTimer = null;
  window.addEventListener("resize", () => { clearTimeout(resizeTimer); resizeTimer = setTimeout(() => { updateColumns(); measureSticky(); updateLongStrip(); }, 120); });
  let stripFrame = 0;
  window.addEventListener("scroll", () => {
    if (stripFrame) return;
    stripFrame = requestAnimationFrame(() => { stripFrame = 0; updateLongStrip(); });
  }, { passive: true });
}

function toggleIn(set, v) { if (set.has(v)) set.delete(v); else set.add(v); }
function afterFilterChange(scrollTop = true) {
  syncFilterButtons();
  renderList();
  if (scrollTop) scrollToNow();
}
function resetFilters() {
  state.search = "";
  el.searchInput.value = "";
  state.categoriesOn.clear();
  state.attrsOn.clear();
  clearNear();
  afterFilterChange();
}

// ---- Routing ----
function route() {
  let hash = decodeURIComponent(location.hash.replace(/^#/, ""));
  if (state.aliasOf.has(hash)) {
    hash = state.aliasOf.get(hash);
    history.replaceState(null, "", "#" + encodeURIComponent(hash));
  }
  let view = "list";
  // Zeitraum in der Adresse: #tag/2026-11-22, #wochenende/…, #woche/…
  const rangeMatch = hash.match(/^(tag|wochenende|woche)\/(\d{4}-\d{2}-\d{2})$/);
  if (rangeMatch) {
    state.period = rangeMatch[1];
    state.anchor = periodStart(rangeMatch[1], rangeMatch[2]);
  }
  // Ohne Hash (Startseite, Zurück aus der Detailansicht) bleibt der
  // zuletzt gewählte Zeitraum.
  if (rangeMatch || hash === "") view = "list";
  else if (hash === "gemerkt") view = "saved";
  else if (hash === "ueber") view = "about";
  else if (hash === "einstellungen") view = "settings";
  else if (hash === "orte" && state.places.length) view = "places";
  else if (hash.startsWith("ort/") && state.placeById.has(hash.slice(4))) view = "place";
  else if (hash && state.byId.has(hash)) view = "detail";

  const fromView = state.view;
  state.view = view;
  if (view === "place") state.placeId = hash.slice(4);
  // Wischen in der Detailansicht blättert durch die Termine der Ansicht,
  // aus der der Termin geöffnet wurde (siehe detailSequence).
  if (view === "detail" && fromView !== "detail") state.detailFrom = fromView;
  el.viewList.hidden = !(view === "list" || view === "saved");
  el.viewDetail.hidden = view !== "detail";
  el.viewAbout.hidden = view !== "about";
  el.viewSettings.hidden = view !== "settings";
  el.viewPlaces.hidden = view !== "places";
  el.viewPlace.hidden = view !== "place";
  const filtersVisible = view === "list";
  el.toolbar.hidden = !filtersVisible;
  if (!filtersVisible) toggleFilterPanel(false);
  syncDateNav();
  const navView = view === "detail" ? "list" : view === "place" ? "places" : view === "settings" ? "about" : view;
  el.navItems.forEach((a) => { a.classList.toggle("is-active", a.dataset.view === navView); });

  if (view === "list" || view === "saved") {
    renderList();
    if (fromView !== "detail") scrollToNow();
  } else if (view === "detail") {
    renderDetail(state.byId.get(hash));
    window.scrollTo({ top: 0 });
  } else if (view === "places") {
    renderPlaces();
    if (fromView !== "place") window.scrollTo({ top: 0 });
  } else if (view === "place") {
    renderPlace(state.placeById.get(hash.slice(4)));
    window.scrollTo({ top: 0 });
  } else if (view === "settings") {
    renderSettings();
    window.scrollTo({ top: 0 });
  } else {
    renderAbout();
    window.scrollTo({ top: 0 });
  }
  if (view !== "detail") state.cameFromList = false;
  measureSticky();
}

// Sticky-Abstände an die tatsächlich gerenderten Höhen anpassen (Header
// mit/ohne Suche, ein- oder mehrzeiliges Kategorie-Menü).
// ---- Spalten ----
// Mehrere Tage nebeneinander, so viele, wie bei mindestens COLUMN_MIN px
// je Spalte in die Breite passen - höchstens so viele, wie Tage angezeigt
// werden (Tablet hoch: Wochenende, quer/Desktop: mehr von der Woche).
// Weitere Tage fließen in die nächste Reihe. Gescrollt wird die ganze
// Seite; im Spaltenmodus wird sie breiter (bis WIDE_MAX) und die Karten
// kompakt (Zeit, "Läuft", Kategorie in einer Zeile über dem Titel).
const COLUMN_MIN = 260;
const COLUMN_GAP = 16;
const WIDE_MAX = 1960;
let shownDays = 1;
function updateColumns(days = shownDays) {
  shownDays = days;
  const avail = Math.min(document.documentElement.clientWidth, WIDE_MAX) - 2 * COLUMN_GAP;
  const fit = Math.floor((avail + COLUMN_GAP) / (COLUMN_MIN + COLUMN_GAP));
  const cols = Math.max(1, Math.min(days, fit));
  const multi = cols > 1;
  document.body.classList.toggle("is-wide", multi);
  el.groups.classList.toggle("is-columns", multi);
  el.groups.style.setProperty("--cols", String(cols));
}

function measureSticky() {
  const root = document.documentElement.style;
  root.setProperty("--hdr", `${el.header.offsetHeight}px`);
  root.setProperty("--tb", `${el.toolbar.hidden ? 0 : el.toolbar.offsetHeight}px`);
}

// Scrollt zur aktuellen Uhrzeit: zum ersten Termin, der jetzt oder später
// beginnt. Alles, was heute schon begonnen hat (auch laufende und
// ganztägige Termine, data-start -1), liegt oberhalb. Beginnt heute nichts
// mehr, ist es der erste Termin eines späteren Tages. Steht davor nichts,
// bleibt die Liste oben.
function scrollToNow() {
  // Nach Entfernung sortiert stehen die Karten nicht in zeitlicher Folge.
  if (state.near.sort && state.near.origin) { window.scrollTo({ top: 0 }); return; }
  const cards = [...el.groups.querySelectorAll(".event-card")];
  const now = instanceNow();
  const cur = minutesOfDay(now);
  const target = cards.find((c) => !("start" in c.dataset) || Number(c.dataset.start) >= cur);
  if (!target || target === cards[0]) { window.scrollTo({ top: 0 }); return; }
  measureSticky();
  const li = target.closest("li");
  const group = target.closest(".day-group");
  const firstInGroup = group.querySelector("li") === li;
  const stuck = el.header.offsetHeight + (el.toolbar.hidden ? 0 : el.toolbar.offsetHeight);
  const heading = group.querySelector(".day-sticky") || group.querySelector(".day-heading");
  const anchor = firstInGroup ? group : li;
  // Platz für die Einträge, deren Karten nach dem Scrollen oberhalb liegen.
  let strip = 0;
  const stripList = firstInGroup ? null : group.querySelector(".long-strip");
  if (stripList) {
    stripList.querySelectorAll("li").forEach((item) => {
      const card = group.querySelector(`.event-card[href="${item.dataset.card}"]`);
      item.hidden = !card || !(card.compareDocumentPosition(target) & Node.DOCUMENT_POSITION_FOLLOWING);
    });
    strip = stripList.offsetHeight;
  }
  const offset = stuck + (firstInGroup ? 0 : heading.offsetHeight + strip) + 8;
  window.scrollTo({ top: Math.max(0, anchor.getBoundingClientRect().top + window.scrollY - offset) });
  updateLongStrip();
}

// Zeitstatus der Karten jede Minute auffrischen (ohne zu scrollen).
// Läuft die Seite über Mitternacht, folgt auch die Datumsleiste dem neuen
// Tag (Beschriftung, frühestes Datum, Zurück-Knopf) - unabhängig davon,
// wann die Instanz zuletzt gebaut wurde.
let shownDay = todayISO();
function refreshTimeStates() {
  const today = todayISO();
  if (today !== shownDay) {
    shownDay = today;
    syncDateNav();
  }
  if ((state.view === "list" || state.view === "saved") && !document.hidden) renderList();
}

// ---- Liste ----

function currentFilters() {
  return {
    today: todayISO(), range: currentRange(), search: state.search,
    categories: state.categoriesOn, categoryGroup: state.categoryGroup, attributes: state.attrsOn
  };
}
// Events of the list or of "Gemerkt", see filterNear for noCoords.
function shownEvents() {
  if (state.view === "saved") return { events: savedEvents(), noCoords: 0 };
  return nearEvents(currentFilters());
}
// Events that match the filters on any day.
function matchingEvents() { return nearEvents({ ...currentFilters(), range: null }).events; }
function nearEvents(filters) {
  return filterNear(filterEvents(state.events, filters), state.near, coordsOf, distanceTo);
}
function savedEvents() {
  const today = todayISO();
  return state.events.filter((ev) => ev.date >= today && saved.has(ev.id));
}

function hasActiveFilters() {
  return state.search || state.categoriesOn.size || state.attrsOn.size || state.near.radius || state.near.sort;
}

function renderList() {
  // Jeder andere Aufbau zeigt bereits die aktuelle Suche: der noch wartende
  // ist damit erledigt.
  if (searchRedraw.pending()) {
    searchRedraw.cancel();
    syncDateNav();
  }
  if (state.view !== "list" && state.view !== "saved") return;
  const { events: results, noCoords } = shownEvents();
  const savedView = state.view === "saved";

  const cancelledCount = results.filter((ev) => ev.cancelled).length;
  el.resultCount.textContent = [
    savedView ? t("list.savedHeading") : "",
    t("list.eventCount", { count: results.length }),
    cancelledCount ? t("list.cancelledCount", { count: cancelledCount }) : ""
  ].filter(Boolean).join(" · ");
  el.resultCount.hidden = results.length === 0;

  const groups = new Map();
  results.forEach((ev) => {
    if (!groups.has(ev.date)) groups.set(ev.date, []);
    groups.get(ev.date).push(ev);
  });
  // Die Uhr nur einmal je Aufbau lesen: instanceNow ist vergleichsweise teuer.
  const now = instanceNow();
  const today = iso(now);
  el.groups.innerHTML = [...groups].map(([date, evs]) => {
    const heading = `<h2 class="day-heading">${escapeHtml(dayHeading(date, now))}</h2>`;
    const long = date === today ? longRunning(evs, now) : [];
    return `<section class="day-group" aria-label="${escapeHtml(longDate(date))}">` +
      (long.length ? `<div class="day-sticky">${heading}${longStripHtml(long)}</div>` : heading) +
      `<ul class="event-list">${evs.map((ev) => cardHtml(ev, now, today)).join("")}</ul></section>`;
  }).join("");
  updateColumns(groups.size || 1);
  updateLongStrip();

  // "Zurück zu heute", wenn ein anderer Zeitraum gewählt ist.
  if (!savedView && !state.search && currentRange().from > todayISO()) {
    el.resultCount.hidden = false;
    el.resultCount.insertAdjacentHTML("beforeend",
      ` · <button type="button" class="link-btn" id="backToToday">${t("period.backToToday")}</button>`);
    $("backToToday").addEventListener("click", () => setRange(state.period, todayISO()));
  }
  if (noCoords) {
    if (el.resultCount.hidden) el.resultCount.textContent = "";
    el.resultCount.hidden = false;
    el.resultCount.insertAdjacentHTML("beforeend", (el.resultCount.textContent ? " · " : "") + escapeHtml(t("near.hidden", { count: noCoords })) +
      ` · <button type="button" class="link-btn" id="nearOff">${t("near.off")}</button>`);
    $("nearOff").addEventListener("click", () => { clearNear(); afterFilterChange(); });
  }

  el.empty.hidden = results.length > 0;
  if (results.length === 0) {
    let title = t("list.emptyNoData");
    let hint = t("list.emptyNoDataHint");
    let action = "";
    let next = null;
    if (savedView) {
      title = t("list.emptySaved");
      hint = t("list.emptySavedHint");
    } else if (!state.search) {
      // Leerer Zeitraum: zum nächsten Tag mit passenden Terminen springen.
      const { to } = currentRange();
      next = matchingEvents().find((ev) => ev.date > to);
      if (next) {
        title = t("list.emptyRange");
        hint = "";
        action = `<br><button type="button" class="btn" id="emptyNext">${escapeHtml(t("list.nextEvent", { day: dayHeading(next.date, instanceNow()) }))}</button>`;
      } else if (hasActiveFilters()) {
        title = t("list.emptyFiltered");
        hint = "";
      }
    } else {
      title = t("list.emptyFiltered");
      hint = "";
    }
    if (!action && !savedView && hasActiveFilters()) {
      action = `<br><button type="button" class="btn" id="emptyReset">${t("filter.reset")}</button>`;
    }
    el.empty.innerHTML = `<strong>${escapeHtml(title)}</strong>${hint ? `<span>${escapeHtml(hint)}</span>` : ""}` + action;
    const reset = $("emptyReset");
    if (reset) reset.addEventListener("click", resetFilters);
    if (next) $("emptyNext").addEventListener("click", () => setRange(state.period, next.date));
  }
}

function categoryLabelHtml(cat) {
  if (!cat) return "";
  return `<span class="category-label">${svg(state.categoryIcons.get(cat) || ICON.fallback)}${escapeHtml(cat)}</span>`;
}

// now/today: Uhr der Instanz, vom Aufrufer einmal für alle Karten gelesen.
function cardHtml(ev, now, today) {
  const time = ev.startTime
    ? `${escapeHtml(ev.startTime)}${ev.endTime ? `<small>– ${escapeHtml(ev.endTime)}</small>` : ""}`
    : `<small>${t("time.allDay")}</small>`;
  const meta = [];
  if (ev.location?.name) meta.push(`<span>${svg(ICON.pin)} ${escapeHtml(ev.location.name)}</span>`);
  const dist = distanceText(distanceTo(ev));
  if (dist) meta.push(`<span class="event-distance"><span class="sr-only">${t("distance.label")}: </span>${escapeHtml(dist)}</span>`);
  const price = priceText(ev.price);
  if (price) meta.push(`<span>${escapeHtml(price)}</span>`);
  const attrIcons = ATTRS.filter((a) => a.key !== "free" && ATTRIBUTES[a.key](ev))
    .map((a) => `<span title="${escapeHtml(a.label)}" aria-label="${escapeHtml(a.label)}">${svg(a.icon)}</span>`).join("");
  if (attrIcons) meta.push(attrIcons);

  // Abgesagte Termine bleiben in der Liste (wer hingehen wollte, soll es
  // erfahren), sind aber deutlich gekennzeichnet: Etikett + durchgestrichener
  // Titel + gedämpfte Karte. Das Etikett ist Text, nicht nur Farbe.
  // Ausverkauft nur, solange der Termin stattfindet.
  const cancelled = ev.cancelled
    ? `<span class="cancelled-badge">${cancelLabel(ev)}</span>`
    : ev.soldOut ? `<span class="soldout-badge">${t("event.soldOut")}</span>` : "";
  // Abgesagt schlägt den Zeitstatus: keine "Läuft"-/"Beendet"-Färbung und
  // kein Etikett.
  const ts = ev.cancelled ? "" : timeState(ev, now);
  const tsBadge = ts === "running"
    ? `<span class="running-badge">${t("event.running")}</span>`
    : ts === "ended" ? `<span class="sr-only">${t("event.ended")}: </span>` : "";
  const isSaved = saved.has(ev.id);
  const start = ev.date === today ? ` data-start="${minutes(ev.startTime) ?? -1}"` : "";
  return `<li class="event-item"><a class="event-card${ev.cancelled ? " event-card--cancelled" : ""}${ts ? ` event-card--${ts}` : ""}"${start} href="#${encodeURIComponent(ev.id)}">` +
    `<div class="event-card__time">${time}</div>` +
    `<div class="event-card__body">${tsBadge}${cancelled}${categoryLabelHtml(ev.category)}` +
    `<h3 class="event-card__title">${escapeHtml(ev.title)}</h3>` +
    `<p class="event-card__meta">${meta.join("")}</p></div>` +
    `</a>` +
    // Merken direkt aus der Liste: eigener Knopf neben (nicht im) Link.
    `<button type="button" class="card-star${isSaved ? " is-active" : ""}" data-star="${escapeHtml(ev.id)}" ` +
    `aria-pressed="${isSaved}" aria-label="${isSaved ? t("event.unsave") : t("event.save")}: ${escapeHtml(ev.title)}" ` +
    `title="${isSaved ? t("event.unsave") : t("event.save")}">${svg(ICON.star)}</button></li>`;
}

// ---- Detail ----
// ---- Orte ----
// Gepflegte Orte der Instanz (data/places.json): Sehenswürdigkeiten,
// Parks, Spielstätten … ohne Datum. build-site resolves each event's place
// (reference from the source, else the match terms) into ev.placeId.
function placeForEvent(ev) {
  return (ev.placeId && state.placeById.get(ev.placeId)) || null;
}
function upcomingAt(place) {
  const today = todayISO();
  return state.events.filter((ev) => ev.date >= today && ev.placeId === place.id);
}
function placeMapUrl(p) {
  if (p.lat || p.lon) return `https://www.openstreetmap.org/?mlat=${p.lat}&mlon=${p.lon}#map=17/${p.lat}/${p.lon}`;
  return `https://www.openstreetmap.org/search?query=${encodeURIComponent(p.address || p.name)}`;
}
// Platzhalter für den Kartenausschnitt (js/ui/map.js lädt erst auf Klick).
function mapSnippetHtml(lat, lon, label) {
  if (!Number.isFinite(lat) || !Number.isFinite(lon) || (!lat && !lon)) return "";
  return `<div class="map-snippet" data-lat="${lat}" data-lon="${lon}" data-label="${escapeHtml(label || "")}" hidden></div>`;
}
function mountExternal(root) {
  mountMaps(root);
  mountImages(root);
}
// Bild von der Quelle (js/ui/image.js lädt es je nach Einstellung).
function imageHtml(ev) {
  if (!ev.image || !/^https:\/\//i.test(ev.image)) return "";
  return `<figure class="event-image" data-src="${escapeHtml(ev.image)}" data-alt="${escapeHtml(t("image.alt", { title: ev.title }))}" hidden></figure>`;
}
function placeTypeLabel(type) {
  return `<span class="category-label">${svg(state.placeTypeIcons.get(type) || ICON.pin)}${escapeHtml(type)}</span>`;
}

function renderPlaces() {
  const types = state.placeTypes.filter((type) => state.places.some((p) => p.type === type.name));
  if (state.placeType && !types.some((type) => type.name === state.placeType)) state.placeType = "";
  const chips = [`<button type="button" class="chip" data-place-type="" aria-pressed="${!state.placeType}">${svg(ICON.pin)}<span>${t("place.all")}</span></button>`]
    .concat(types.map((type) => `<button type="button" class="chip" data-place-type="${escapeHtml(type.name)}" aria-pressed="${state.placeType === type.name}">` +
      `${svg(type.icon)}<span>${escapeHtml(type.name)}</span></button>`));
  const shown = types.filter((type) => !state.placeType || type.name === state.placeType);
  const groups = shown.map((type) => {
    const list = state.places.filter((p) => p.type === type.name);
    return `<section class="place-group"><h2 class="day-heading">${escapeHtml(type.name)}</h2><ul class="place-list">` +
      list.map((p) => {
        const n = upcomingAt(p).length;
        return `<li><a class="event-card place-card" href="#ort/${encodeURIComponent(p.id)}">` +
          `<div class="event-card__body">${placeTypeLabel(p.type)}` +
          `<h3 class="event-card__title">${escapeHtml(p.name)}</h3>` +
          `<p class="event-card__meta">${p.address ? `<span>${svg(ICON.pin)} ${escapeHtml(p.address)}</span>` : ""}` +
          `${n ? `<span class="place-count">${t("list.eventCount", { count: n })}</span>` : ""}</p>` +
          `</div></a></li>`;
      }).join("") + `</ul></section>`;
  }).join("");
  el.viewPlaces.innerHTML =
    `<h1 class="sr-only" id="placesHeading">${t("place.heading")}</h1>` +
    `<div class="fp-chips place-types" role="group" aria-label="${t("place.heading")}">${chips.join("")}</div>` +
    groups;
  el.viewPlaces.querySelectorAll(".place-card").forEach((a) => { a.addEventListener("click", () => { state.cameFromPlaces = true; }); });
  el.viewPlaces.querySelectorAll("[data-place-type]").forEach((b) => {
    b.classList.toggle("is-active", b.getAttribute("aria-pressed") === "true");
    b.addEventListener("click", () => { state.placeType = b.dataset.placeType; renderPlaces(); });
  });
}

function hoursHtml(p) {
  const now = instanceNow();
  const st = p.hoursRules?.length ? hoursStatus(p.hoursRules, now, state.holidays) : null;
  const holiday = state.holidays.has(iso(now));
  const status = st
    ? `<span class="hours-status hours-status--${st.isOpen ? "open" : "closed"}">${escapeHtml(hoursText(st, now))}${holiday ? ` (${t("hours.holidayToday")})` : ""}</span>`
    : "";
  const periods = p.hoursView.map((h) => {
    const current = p.hoursView.length > 1 && h.dates && h.dates.length && hoursRuleOn({ dates: h.dates }, now, false);
    const caption = h.title ? `<caption>${escapeHtml(h.title)}${current ? ` (${t("hours.currentPeriod")})` : ""}</caption>` : "";
    const rows = h.rows.map((r) => `<tr><th scope="row">${escapeHtml(r.days || "")}</th><td>${escapeHtml(r.times)}</td></tr>`).join("");
    return `<table class="hours${current ? " is-current" : ""}">${caption}${rows}</table>`;
  }).join("");
  return `${t("hours.label")}${status}${periods}`;
}

// Quelle einer Ortsangabe (places.json "origin", geprüft in places/origin.go).
function originHtml(p, key, label) {
  const o = p.origin?.[key];
  if (!o?.name) return "";
  const name = o.url ? extLink(o.url, escapeHtml(o.name)) : escapeHtml(o.name);
  const checked = /^\d{4}-\d{2}-\d{2}$/.test(o.checked || "") ? `, ${t("place.originChecked", { date: dateText(o.checked) })}` : "";
  return `<small class="place-origin">${label ? `${label} – ` : ""}` +
    `${o.unconfirmed ? `<span class="origin-unconfirmed">${t("place.originUnconfirmed")}</span> · ` : ""}` +
    `${t("place.origin")} ${name}${checked}</small>`;
}

function renderPlace(p) {
  const facts = [];
  if (p.address) facts.push(fact(ICON.pin, `${escapeHtml(p.address)}<small>${extLink(placeMapUrl(p), t("place.openMap"))}</small>${originHtml(p, "address")}`));
  else facts.push(fact(ICON.pin, extLink(placeMapUrl(p), t("place.openMap"))));
  if (p.hoursView?.length) facts.push(fact(ICON.clock, hoursHtml(p) + originHtml(p, "hours")));
  if (p.openingHours) facts.push(fact(ICON.clock, `${t("hours.label")}: ${escapeHtml(p.openingHours)}${originHtml(p, "openingHours")}`));
  if (p.season) facts.push(fact(ICON.calendar, `${t("place.season")}: ${escapeHtml(p.season)}${originHtml(p, "season")}`));
  const otherOrigins = (p.description ? originHtml(p, "description", t("place.description")) : "") + (p.url ? originHtml(p, "url", t("place.website")) : "");
  const events = upcomingAt(p);
  const shown = events.slice(0, 30);
  const now = instanceNow();
  const today = iso(now);
  el.viewPlace.innerHTML =
    `<div class="detail__bar"><button type="button" class="detail__back" id="placeBack">${svg(ICON.back)} ${t("place.all")}</button></div>` +
    placeTypeLabel(p.type) +
    `<h1 class="detail__title">${escapeHtml(p.name)}</h1>` +
    `<ul class="facts">${facts.join("")}</ul>` +
    mapSnippetHtml(Number(p.lat), Number(p.lon), p.name) +
    (p.description ? `<p class="detail__desc">${linkify(p.description, textLink)}</p>` : "") +
    `<div class="btn-row">` +
    `<button type="button" class="btn" id="placeShare">${svg(ICON.share)} ${t("event.share")}</button>` +
    (placeFeedPath(feeds(), p.id) ? `<button type="button" class="btn" id="placeSubscribe">${svg(ICON.calendarPlus)} ${t("subscribe.button")}</button>` : "") +
    (p.url ? extLink(p.url, t("place.website"), "btn btn--primary") : "") +
    `</div>` +
    (otherOrigins ? `<p class="place-origins">${otherOrigins}</p>` : "") +
    `<h2 class="place-events-heading">${t("place.upcoming")}${events.length ? ` (${events.length})` : ""}</h2>` +
    (shown.length
      ? `<ul class="event-list place-events">${shown.map((ev) => cardHtml(ev, now, today)).join("")}</ul>` +
        (events.length > shown.length ? `<p class="static-more">${t("place.moreEvents", { count: events.length - shown.length })}</p>` : "")
      : `<p class="place-none">${t("place.noUpcoming")}</p>`);
  $("placeBack").addEventListener("click", () => {
    if (history.length > 1 && state.cameFromPlaces) history.back();
    else location.hash = "orte";
  });
  $("placeShare").addEventListener("click", () => sharePlace(p));
  if ($("placeSubscribe")) $("placeSubscribe").addEventListener("click", () => openSubscribe([{ label: p.name, path: placeFeedPath(feeds(), p.id) }]));
  mountExternal(el.viewPlace);
  // Termin aus der Ortsseite öffnen: "Zurück" führt wieder hierher.
  el.viewPlace.querySelector(".place-events")?.addEventListener("click", (e) => {
    if (e.target.closest(".event-card")) state.cameFromList = true;
    const star = e.target.closest("[data-star]");
    if (star) { toggleSaved(star.dataset.star); renderPlace(p); }
  });
  el.main.focus({ preventScroll: true });
}

function renderDetail(ev) {
  const facts = [];
  let map = "";
  facts.push(fact(ICON.calendar, escapeHtml(longDate(ev.date))));
  facts.push(fact(ICON.clock, escapeHtml(timeText(ev))));
  if (ev.location && (ev.location.name || ev.location.address)) {
    // Adresse bevorzugen: der Name ist manchmal nur ein Raum ("Bewegungsraum").
    const q = ev.location.address || ev.location.name;
    const mapUrl = `https://www.openstreetmap.org/search?query=${encodeURIComponent(q)}`;
    const place = placeForEvent(ev);
    const dist = distanceText(distanceTo(ev));
    facts.push(fact(ICON.pin, `${escapeHtml(ev.location.name || ev.location.address)}` +
      `<small>${ev.location.name && ev.location.address ? escapeHtml(ev.location.address) + " · " : ""}` +
      `${dist ? `<span class="event-distance">${escapeHtml(t("distance.away", { distance: dist }))}</span> · ` : ""}` +
      `${extLink(mapUrl, t("place.openMap"))}` +
      `${place ? ` · <a href="#ort/${encodeURIComponent(place.id)}">${t("place.about")}</a>` : ""}</small>`));
    // Koordinaten aus der Quelle, sonst die des erkannten Orts.
    const label = ev.location.name || ev.location.address;
    if (ev.location.lat != null && ev.location.lng != null) map = mapSnippetHtml(Number(ev.location.lat), Number(ev.location.lng), label);
    else if (place) map = mapSnippetHtml(Number(place.lat), Number(place.lon), label);
  }
  const priceBits = [priceText(ev.price)];
  if (ev.ticketRequired) priceBits.push(t("attribute.ticket"));
  priceBits.push(ev.registrationRequired ? t("attribute.registration") : t("attribute.noRegistration"));
  facts.push(fact(ICON.coin, escapeHtml(priceBits.filter(Boolean).join(" · "))));
  if (ev.familyFriendly) facts.push(fact(ICON.family, escapeHtml(t("attribute.family"))));
  if (ev.organizer) facts.push(fact(ICON.users, escapeHtml(ev.organizer)));

  const external = ev.url && !isSelfLink(ev.url)
    ? extLink(ev.url, t("event.toOrganiser"), "btn btn--primary")
    : "";

  // Derselbe Termin kann aus mehreren Quellen stammen (vom Backend
  // zusammengeführt, siehe writer.MergeAcrossSources): alle nennen,
  // die angezeigte Version zuerst.
  const sourceLabel = (name) => {
    if (name === "inbox") return t("event.enteredByHand");
    const src = state.sources.get(name);
    return src ? src.label : name;
  };
  const srcNames = (ev.sources?.length ? ev.sources : [ev.source]).filter(Boolean);
  const srcLabel = [...new Set(srcNames.map(sourceLabel))].join(", ");
  const sourceLine = [srcLabel ? `${srcNames.length > 1 ? t("event.sources") : t("event.source")}: ${escapeHtml(srcLabel)}` : "",
    state.generatedAt ? t("event.updated", { when: relativeTime(state.generatedAt) }) : ""].filter(Boolean).join(" · ");

  const isSaved = saved.has(ev.id);
  state.detailId = ev.id;
  const { prev, next } = detailNeighbours(ev);
  const navBtn = (id, icon, label, target) =>
    `<button type="button" class="icon-btn detail__nav" id="${id}"${target ? "" : " disabled"} ` +
    `aria-label="${escapeHtml(target ? `${label}: ${target.title}` : label)}" title="${label}">${svg(icon)}</button>`;
  el.viewDetail.innerHTML =
    `<div class="detail__bar">` +
    `<button type="button" class="detail__back" id="detailBack">${svg(ICON.back)} ${t("event.back")}</button>` +
    `<div class="detail__actions">` +
    navBtn("detailPrev", ICON.back, t("event.previous"), prev) +
    navBtn("detailNext", ICON.forward, t("event.next"), next) +
    `<button type="button" class="icon-btn star-btn${isSaved ? " is-active" : ""}" id="detailStar" aria-pressed="${isSaved}" ` +
    `aria-label="${isSaved ? t("event.unsave") : t("event.save")}" title="${isSaved ? t("event.unsave") : t("event.save")}">${svg(ICON.star)}</button>` +
    `</div></div>` +
    (ev.cancelled
      ? `<div class="cancelled-notice" role="status"><strong>${cancelLabel(ev)}</strong> ${ev.postponed ? t("event.postponedNotice") : t("event.cancelledNotice")}</div>`
      : ev.soldOut
        ? `<p class="soldout-notice" role="status"><span class="soldout-badge">${t("event.soldOut")}</span> ${t("event.soldOutNotice")}</p>`
        : "") +
    categoryLabelHtml(ev.category) +
    `<h1 class="detail__title${ev.cancelled ? " is-cancelled" : ""}">${escapeHtml(ev.title)}</h1>` +
    imageHtml(ev) +
    `<ul class="facts">${facts.join("")}</ul>` +
    map +
    (ev.description ?`<p class="detail__desc">${linkify(ev.description, textLink)}</p>` : "") +
    `<div class="btn-row">` +
    (eventIcsPath(feeds(), ev.id)
      ? `<a class="btn" id="detailIcs" href="${escapeHtml(eventIcsPath(feeds(), ev.id))}" download="${escapeHtml(ev.id)}.ics">${svg(ICON.calendarPlus)} ${t("event.addToCalendar")}</a>`
      : "") +
    `<button type="button" class="btn" id="detailShare">${svg(ICON.share)} ${t("event.share")}</button>` +
    `</div>` +
    (external ? `<div class="btn-row" style="margin-top:var(--space-2)">${external}</div>` : "") +
    (sourceLine ? `<p class="detail__source">${sourceLine}</p>` : "");

  $("detailBack").addEventListener("click", () => {
    if (state.cameFromList && history.length > 1) history.back();
    else location.hash = "";
  });
  $("detailStar").addEventListener("click", () => {
    toggleSaved(ev.id);
    renderDetail(ev);
  });
  $("detailPrev").addEventListener("click", () => showNeighbour(-1));
  $("detailNext").addEventListener("click", () => showNeighbour(1));
  $("detailShare").addEventListener("click", () => shareEvent(ev));
  mountExternal(el.viewDetail);
  el.main.focus({ preventScroll: true });
}

// ---- Blättern in der Detailansicht ----
// Reihenfolge wie in der Ansicht, aus der der Termin geöffnet wurde: Liste
// mit den gesetzten Filtern (über den Zeitraum hinaus), "Gemerkt" oder die
// Ortsseite. Ist der Termin dort nicht enthalten (direkt aufgerufener
// Link), alle kommenden Termine.
function detailSequence(ev) {
  const today = todayISO();
  const place = state.detailFrom === "place" && state.placeById.get(state.placeId);
  let seq = state.detailFrom === "saved"
    ? savedEvents()
    : place ? upcomingAt(place) : matchingEvents();
  if (!seq.includes(ev)) seq = state.events.filter((e) => e.date >= today);
  return seq;
}
function detailNeighbours(ev) {
  const seq = detailSequence(ev);
  const i = seq.indexOf(ev);
  if (i < 0) return { prev: null, next: null };
  return { prev: seq[i - 1] || null, next: seq[i + 1] || null };
}

// dir: 1 = nächster, -1 = vorheriger Termin. replaceState statt neuem
// Verlaufseintrag: "Zurück" führt weiter direkt in die Liste.
function showNeighbour(dir) {
  const cur = state.byId.get(state.detailId);
  if (!cur || sliding) return;
  const target = detailNeighbours(cur)[dir > 0 ? "next" : "prev"];
  if (!target) { snapBack(el.viewDetail); return; }
  slide(el.viewDetail, dir, () => {
    history.replaceState(null, "", `#${encodeURIComponent(target.id)}`);
    route();
  });
}

// ---- Blättern durch die Zeiträume (Liste) ----
// Wie die Pfeile in der Datumsleiste: einen Tag bzw. eine Woche weiter
// oder zurück, nie vor heute; mit Suche gilt die Liste für alle Tage.
function canStepRange(dir) {
  if (state.search) return false;
  return dir > 0 || currentRange().from > todayISO();
}
function stepRange(dir) {
  setRange(state.period, stepDay(state.period, currentRange(), dir));
}
function slideRange(dir) {
  if (sliding || !canStepRange(dir)) { snapBack(el.viewList); return; }
  slide(el.viewList, dir, () => stepRange(dir));
}

// ---- Wisch-Animation ----
const SLIDE_MS = 180;
let sliding = false;
function motionOk() {
  return !(window.matchMedia && matchMedia("(prefers-reduced-motion: reduce)").matches);
}
function resetSlide(v) {
  v.style.transition = "";
  v.style.transform = "";
  v.style.opacity = "";
  v.classList.remove("is-sliding");
}
function snapBack(v) {
  if (!v.classList.contains("is-sliding")) return;
  v.style.transition = `transform ${SLIDE_MS}ms ease-out`;
  v.style.transform = "";
  setTimeout(() => resetSlide(v), SLIDE_MS + 20);
}
// Ansicht v zur Seite hinaus, change() tauscht den Inhalt, dann von der
// anderen Seite herein. dir 1 = vorwärts (Inhalt wandert nach links).
function slide(v, dir, change) {
  if (!motionOk()) { resetSlide(v); change(); return; }
  const shift = Math.round(v.offsetWidth * 0.35);
  sliding = true;
  v.classList.add("is-sliding");
  v.style.transition = `transform ${SLIDE_MS}ms ease-in, opacity ${SLIDE_MS}ms ease-in`;
  v.style.transform = `translateX(${-dir * shift}px)`;
  v.style.opacity = "0";
  setTimeout(() => {
    change();
    v.style.transition = "none";
    v.style.transform = `translateX(${dir * shift}px)`;
    void v.offsetWidth;
    v.style.transition = `transform ${SLIDE_MS}ms ease-out, opacity ${SLIDE_MS}ms ease-out`;
    v.style.transform = "";
    v.style.opacity = "";
    setTimeout(() => { resetSlide(v); sliding = false; }, SLIDE_MS + 20);
  }, SLIDE_MS);
}

// Liegt el (bis zur Grenze stop) in einem Bereich, der selbst waagerecht
// scrollt? Dann gehören Wischen und Pfeiltasten diesem Bereich.
function inHorizontalScroller(node, stop) {
  for (let n = node; n && n !== stop && n.nodeType === 1; n = n.parentElement) {
    if (n.scrollWidth > n.clientWidth + 1 && /(auto|scroll)/.test(getComputedStyle(n).overflowX)) return true;
  }
  return false;
}
function isZoomed() {
  return Boolean(window.visualViewport && window.visualViewport.scale > 1.01);
}
// Hineingezoomt verschiebt waagerechtes Wischen den Ausschnitt, statt zu
// blättern: .is-zoomed hebt touch-action: pan-y auf (style.css).
function bindZoomState() {
  if (!window.visualViewport) return;
  const sync = () => document.documentElement.classList.toggle("is-zoomed", isZoomed());
  window.visualViewport.addEventListener("resize", sync);
  sync();
}

// Wischen auf v: nur bei überwiegend waagerechter Bewegung (senkrecht
// scrollt die Seite wie gewohnt, touch-action im CSS). Berührungen am
// Bildschirmrand bleiben der Zurück-Geste des Systems. Nach links wischen
// = vorwärts (dir 1), nach rechts = zurück (dir -1).
//   active()   ob die Ansicht gerade wischbar ist
//   canGo(dir) ob es in diese Richtung weitergeht
//   go(dir)    blättern (mit Animation, siehe slide)
function bindSwipe(v, { active, canGo, go }) {
  const EDGE = 24, LOCK = 10;
  let sw = null;
  v.addEventListener("touchstart", (e) => {
    sw = null;
    if (!active() || sliding || isZoomed() || e.touches.length !== 1) return;
    const t = e.touches[0];
    if (t.clientX < EDGE || t.clientX > window.innerWidth - EDGE) return;
    if (inHorizontalScroller(e.target, v)) return;
    sw = { x: t.clientX, y: t.clientY, dx: 0, lock: "", time: Date.now(), next: canGo(1), prev: canGo(-1) };
  }, { passive: true });
  v.addEventListener("touchmove", (e) => {
    if (!sw) return;
    if (e.touches.length !== 1) { sw = null; snapBack(v); return; }
    const t = e.touches[0];
    const dx = t.clientX - sw.x, dy = t.clientY - sw.y;
    if (!sw.lock) {
      if (Math.abs(dx) < LOCK && Math.abs(dy) < LOCK) return;
      sw.lock = Math.abs(dx) > Math.abs(dy) ? "x" : "y";
    }
    if (sw.lock !== "x") return;
    sw.dx = dx;
    if (!motionOk()) return;
    // Ohne Weiter in dieser Richtung nur ein gebremstes Nachgeben.
    const has = dx < 0 ? sw.next : sw.prev;
    v.classList.add("is-sliding");
    v.style.transition = "none";
    v.style.transform = `translateX(${has ? dx : dx / 4}px)`;
  }, { passive: true });
  v.addEventListener("touchend", () => {
    if (sw?.lock !== "x") { sw = null; return; }
    const { dx, time } = sw;
    const dir = dx < 0 ? 1 : -1;
    const has = dir > 0 ? sw.next : sw.prev;
    sw = null;
    const far = Math.abs(dx) > Math.min(80, v.offsetWidth * 0.25);
    const flick = Math.abs(dx) > 30 && Date.now() - time < 250;
    if ((far || flick) && has) go(dir);
    else snapBack(v);
  });
  v.addEventListener("touchcancel", () => { if (sw) { sw = null; snapBack(v); } });
}

function fact(icon, html) {
  return `<li>${svg(icon)}<div>${html}</div></li>`;
}

// Der Backend-Fallback-Link zeigt auf diese Seite selbst (baseUrl/#id) -
// als "Zur Veranstaltung"-Button wäre das ein Link im Kreis.
function isSelfLink(url) {
  const base = (state.site.baseUrl || "").replace(/\/+$/, "");
  return (base && url.startsWith(base + "/#")) || url.startsWith("#");
}

// Die App teilt immer ihren eigenen Link /#<id>. Die statischen Seiten
// (OL_STATIC_PAGES) teilen ihre Adresse termine/<id>.html selbst.
function eventLink(ev) {
  return location.href.split("#")[0] + "#" + encodeURIComponent(ev.id);
}

// Verschoben ist eine Absage für diesen Tag (postponed kommt immer mit
// cancelled), nur anders benannt.
function cancelLabel(ev) {
  return ev.postponed ? t("event.postponed") : t("event.cancelled");
}

function shareEvent(ev) {
  const text = `${ev.cancelled ? cancelLabel(ev) + ": " : ev.soldOut ? t("event.soldOut") + ": " : ""}${ev.title} · ${dayHeading(ev.date, instanceNow())}${ev.startTime ? ", " + ev.startTime : ""}`;
  shareLink(ev.title, text, eventLink(ev));
}
function sharePlace(p) {
  const url = location.href.split("#")[0] + "#ort/" + encodeURIComponent(p.id);
  shareLink(p.name, [p.type, p.address].filter(Boolean).join(" · "), url);
}
function shareLink(title, text, url) {
  if (navigator.share) {
    // Rejects when the visitor closes the share sheet; nothing to report.
    navigator.share({ title, text, url }).catch(() => {});
    return;
  }
  if (navigator.clipboard) {
    navigator.clipboard.writeText(url).then(() => toast(t("common.linkCopied")), () => toast(url));
  } else {
    toast(url);
  }
}

// ---- Kalender (.ics) ----
// build-site schreibt die Dateien (kalender/, backend/internal/site/feeds.go)
// und listet sie in data/site.json unter "feeds". Ohne Termine gibt es
// keine Feeds, dann fehlen die Knöpfe.
function feeds() { return (state.site?.feeds) || null; }
function openSubscribe(options) {
  let dlg = $("subscribeDialog");
  if (!dlg) {
    dlg = document.createElement("dialog");
    dlg.id = "subscribeDialog";
    dlg.className = "subscribe-dialog";
    dlg.setAttribute("aria-labelledby", "subscribeHead");
    document.body.appendChild(dlg);
    dlg.addEventListener("click", (e) => {
      if (e.target === dlg) { dlg.close(); return; }
      const copy = e.target.closest("[data-copy]");
      if (!copy) return;
      const url = copy.dataset.copy;
      if (navigator.clipboard?.writeText) {
        navigator.clipboard.writeText(url).then(() => toast(t("common.linkCopied")), () => toast(url));
      } else {
        toast(url);
      }
    });
  }
  const base = location.href.split("#")[0];
  dlg.innerHTML =
    `<h2 id="subscribeHead">${t("subscribe.title")}</h2>` +
    `<p class="subscribe-dialog__intro">${t("subscribe.intro")}</p>` +
    options.map((o) => {
      const url = new URL(o.path, base).href;
      const webcal = url.replace(/^https?:/i, "webcal:");
      return `<section class="subscribe-feed"><h3>${escapeHtml(o.label)}</h3><div class="btn-row">` +
        `<a class="btn btn--primary" href="${escapeHtml(webcal)}">${svg(ICON.calendarPlus)} ${t("subscribe.open")}</a>` +
        `<button type="button" class="btn" data-copy="${escapeHtml(url)}">${svg(ICON.share)} ${t("subscribe.copy")}</button>` +
        `</div></section>`;
    }).join("") +
    `<p class="subscribe-dialog__hint">${t("subscribe.copyHint")}</p>` +
    `<form method="dialog"><button class="btn">${t("common.close")}</button></form>`;
  if (typeof dlg.showModal === "function") dlg.showModal();
  else dlg.setAttribute("open", "");
}

// ---- Über ----
function renderAbout() {
  const s = state.site;
  const paras = String(s.about || s.description || "").split(/\n\s*\n/).filter(Boolean)
    .map((p) => `<p>${escapeHtml(p)}</p>`).join("");

  const sources = [...state.sources.values()].map((src) => {
    const name = src.name === "inbox" ? t("event.enteredByHand") : src.label;
    const label = src.homepage
      ? extLink(src.homepage, escapeHtml(name))
      : escapeHtml(name);
    const when = src.lastSuccess ? `<small>${t("event.updated", { when: relativeTime(new Date(src.lastSuccess)) })}</small>` : "";
    return `<li><span>${label}</span>${when}</li>`;
  }).join("");

  el.viewAbout.innerHTML =
    `<h1>${escapeHtml(s.name || document.title)}</h1>` + paras +
    (s.submitUrl ? `<h2>${t("about.submit")}</h2><p>${siteLink(s.submitUrl, t("about.submitButton"), "btn")}</p>` : "") +
    (sources ? `<h2>${t("about.sources")}</h2><ul class="source-list">${sources}</ul>` : "") +
    `<h2>${t("about.feedback")}</h2>` +
    (s.issuesUrl ? feedbackBlock(t("about.feedbackSite"), s.issuesUrl) : "") +
    feedbackBlock(t("about.feedbackCore"), CORE_ISSUES_URL) +
    `<p style="margin-top:var(--space-5)"><small>${extLink(CORE_HOMEPAGE, t("about.poweredBy"))}</small></p>`;
}

// Ein Issue-Tracker als Linkzeile. Bei GitHub (".../issues") führen
// "Fehler melden" und "Idee vorschlagen" direkt zu den Formularen
// bug.yml/feature.yml, bei anderen Trackern gibt es nur den einen Link.
function feedbackBlock(title, url) {
  const base = String(url).trim().replace(/\/+$/, "");
  const links = /^https:\/\/github\.com\/[^/]+\/[^/]+\/issues$/i.test(base)
    ? [
        extLink(`${base}/new?template=bug.yml`, t("about.feedbackBug")),
        extLink(`${base}/new?template=feature.yml`, t("about.feedbackFeature")),
        extLink(base, t("about.feedbackAll"))
      ]
    : [extLink(base, t("about.feedbackAll"))];
  return `<div class="feedback"><h3>${escapeHtml(title)}</h3><p>${links.join("")}</p></div>`;
}

// ---- Einstellungen ----
// Alles nur auf diesem Gerät (device-settings.js). Jede Wahl wird sofort
// gespeichert; die Liste unten zeigt, was openLitfass abgelegt hat.
const SETTING_CHOICES = {
  theme: [["system", t("settings.themeSystem")], ["light", t("settings.themeLight")], ["dark", t("settings.themeDark")]],
  maps: [["click", t("settings.externalClick")], ["auto", t("settings.externalAuto")], ["off", t("settings.externalOff")]],
  images: [["click", t("settings.externalClick")], ["auto", t("settings.externalAuto")], ["off", t("settings.externalOff")]]
};

function settingGroup(name, label, hint) {
  const current = settings.get(name);
  const disabled = settings.readOnly ? " disabled" : "";
  const chips = SETTING_CHOICES[name].map(([value, text]) =>
    `<label class="chip${value === current ? " is-active" : ""}">` +
    `<input type="radio" class="sr-only" name="setting-${name}" value="${value}"${value === current ? " checked" : ""}${disabled}>` +
    `${text}</label>`).join("");
  return `<fieldset class="setting" data-setting="${name}"><legend>${label}</legend>` +
    (hint ? `<p class="setting__hint">${hint}</p>` : "") +
    `<div class="fp-chips">${chips}</div></fieldset>`;
}

function localEntryLabel(key, value) {
  if (key === "openlitfass:settings") return t("storage.settings");
  if (key === "openlitfass:theme") return t("storage.legacyTheme");
  if (key.startsWith("openlitfass:saved:")) {
    let n = 0;
    try { const v = JSON.parse(value); if (Array.isArray(v)) n = v.length; } catch (_) { /* leer */ }
    return t("storage.savedEvents", { count: n });
  }
  return t("storage.otherEntry");
}

function renderSettings() {
  const entries = settings.entries();
  const rows = entries.map((e) => {
    const size = new Blob([e.key + e.value]).size;
    return `<li><span>${escapeHtml(localEntryLabel(e.key, e.value))}<br><small><code>${escapeHtml(e.key)}</code> · ${sizeText(size)}</small></span>` +
      `<button type="button" class="btn btn--small" data-remove="${escapeHtml(e.key)}">${t("storage.delete")}</button></li>`;
  }).join("");

  el.viewSettings.innerHTML =
    `<h1>${t("settings.label")}</h1><p>${t("settings.intro")}</p>` +
    (settings.readOnly ? `<p class="setting__warn" role="status">${t("settings.readOnly")}</p>` : "") +
    `<h2>${t("settings.appearance")}</h2>` +
    settingGroup("theme", t("settings.theme")) +
    `<h2>${t("settings.external")}</h2><p>${t("settings.externalIntro")}</p>` +
    settingGroup("maps", t("settings.maps"), t("settings.mapsHint")) +
    settingGroup("images", t("settings.images"), t("settings.imagesHint")) +
    `<h2>${t("storage.heading")}</h2>` +
    (rows ? `<ul class="source-list local-data">${rows}</ul>` : `<p>${t("storage.none")}</p>`) +
    `<p><small>${t("storage.offlineCopy")}</small></p>` +
    `<p><button type="button" class="btn" id="clearAllData">${t("storage.clear")}</button></p>`;
}

function bindSettings() {
  el.viewSettings.addEventListener("change", (e) => {
    const input = e.target.closest("input[type=radio]");
    const group = input?.closest("[data-setting]");
    if (!group) return;
    settings.set(group.dataset.setting, input.value);
    syncThemeToggle();
    renderSettings();
    toast(t("settings.saved"));
  });
  el.viewSettings.addEventListener("click", (e) => {
    const remove = e.target.closest("[data-remove]");
    if (remove) {
      const key = remove.dataset.remove;
      settings.remove(key);
      if (key === SAVED_KEY) {
        saved.clear();
        updateSavedCount();
      }
      syncThemeToggle();
      renderSettings();
      toast(t("storage.deleted"));
      return;
    }
    if (e.target.closest("#clearAllData")) {
      if (!window.confirm(t("storage.clearConfirm"))) return;
      settings.clearAll().then(() => {
        saved.clear();
        updateSavedCount();
        syncThemeToggle();
        renderSettings();
        toast(t("storage.cleared"));
      });
    }
  });
}

// ---- Hilfen ----
let toastTimer = null;
function toast(text) {
  el.toast.textContent = text;
  el.toast.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { el.toast.hidden = true; }, 2500);
}

// Externe Links: öffnen in neuem Tab und tragen dasselbe Symbol wie
// "Zur Veranstaltung", damit man vor dem Antippen sieht, dass es die
// Seite verlässt. html ist bereits escapter Linktext.
function extLink(url, html, cls) {
  return `<a${cls ? ` class="${cls}"` : ""} href="${escapeHtml(safeUrl(url))}" target="_blank" rel="noopener">` +
    `${html}<span class="ext-icon">${svg(ICON.external)}</span><span class="sr-only"> ${t("common.newTab")}</span></a>`;
}
// Links aus der Konfiguration (Impressum, Termin melden …): extern
// gekennzeichnet, wenn sie die Seite verlassen.
function textLink(url) { return extLink(url, escapeHtml(url)); }
function siteLink(url, html, cls) {
  if (isExternal(url, location.href)) return extLink(url, html, cls);
  return `<a${cls ? ` class="${cls}"` : ""} href="${escapeHtml(safeUrl(url))}">${html}</a>`;
}

// ---- PWA ----
if ("serviceWorker" in navigator && (location.protocol === "https:" || location.hostname === "localhost")) {
  window.addEventListener("load", () => {
    navigator.serviceWorker.register("sw.js").catch((err) => console.warn("Service Worker:", err));
  });
}
