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
import { settings } from "./device-settings.js";
import { t } from "./i18n.js";
import { ICON, svg } from "./icons.js";
import { iso, longRunning, periodStart, stepDay } from "./lib/dates.js";
import { eventIcsPath, placeFeedPath, subscribeOptions } from "./lib/feeds.js";
import { toggleCategory } from "./lib/filter.js";
import { dateText, dayHeading, distanceText, hoursText, longDate, priceText, relativeTime, sizeText, timeText } from "./lib/format.js";
import { hoursRuleOn, hoursStatus } from "./lib/hours.js";
import { escapeHtml, linkify } from "./lib/html.js";
import { debounce } from "./lib/search.js";
import { $, bindElements, currentRange, distanceTo, el, feeds, hasActiveFilters, instanceNow, matchingEvents, nextEventAfterRange, saved, savedEvents, shownEvents, state, todayISO, upcomingAt } from "./state.js";
import { cancelLabel, cardHtml, categoryLabel, longStripHtml, placeTypeLabel, syncSavedCount, toggleSaved, toggleStar, updateLongStrip } from "./ui/cards.js";
import { buildFilterPanel, syncFilters, toggleFilterPanel } from "./ui/filter-panel.js";
import { measureSticky, scrollToNow, updateColumns } from "./ui/layout.js";
import { eventImage, extLink, fact, mapSnippet, mountExternal, siteLink, textLink } from "./ui/markup.js";
import { Near, buildNearMenu } from "./ui/near.js";
import { openSubscribe, shareEvent, sharePlace } from "./ui/share.js";
import { Suggest } from "./ui/suggest.js";
import { Swipe, bindZoomState, inHorizontalScroller, isSliding, slide, snapBack } from "./ui/swipe.js";
import { bindThemeToggle, syncThemeToggle } from "./ui/theme.js";
import { toast } from "./ui/toast.js";
import { buildToolbar, syncToolbar } from "./ui/toolbar.js";

// ---- Projekt ----
// Die Software selbst, unabhängig von der Instanz: Ziel für "Erstellt mit
// openLitfass" und für Fehlermeldungen zur Software auf der Über-Seite.
const CORE_HOMEPAGE = "https://openlitfass.org";
const CORE_ISSUES_URL = "https://github.com/schreibtischhelden/openlitfass/issues";

bindElements();

// ---- Suche ----

// Der Aufbau der Liste kostet bei vielen Treffern weit mehr als ein
// Tastendruck dauert, deshalb erst in einer Tipppause. 300 ms liegen über
// dem mittleren Tastenabstand am Schreibtisch (rund 240 ms).
const SEARCH_DELAY_MS = 300;
const searchRedraw = debounce(() => {
  syncToolbar();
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
  saved.rename(state.aliasOf);

  buildToolbar();
  buildNearMenu();
  buildFilterPanel();
  syncFilters();
  renderFooter();
  syncSavedCount();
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

function toggleCategoryFilter(name) {
  toggleCategory(state.categoriesOn, name, state.categoryGroup, (state.groupMembers.get(name) || []).map((m) => m.name));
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
  syncToolbar();
  renderList();
  scrollToNow();
}

function clearRow(row) {
  if (row === "categories") state.categoriesOn.clear();
  if (row === "quick") state.attrsOn.clear();
  if (row === "near") near.clear();
  if (row === "search") {
    state.search = "";
    el.searchInput.value = "";
  }
  afterFilterChange();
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

// ---- Suchvorschläge ----
// Ort und Name übernehmen den Text in die Suche, ein Typ setzt den
// Kategorie-Filter.
const near = new Near(() => afterFilterChange(false));

let suggestions;
function applySuggestion(s) {
  if (s.type === "type") {
    // Typ = Kategorie: als Filter setzen, Suchtext leeren.
    state.categoriesOn.add(s.label);
    state.search = "";
    el.searchInput.value = "";
    if (el.searchClear) el.searchClear.hidden = true;
    suggestions.close();
    syncToolbar();
    afterFilterChange();
    return;
  }
  el.searchInput.value = s.label;
  state.search = s.label.toLowerCase();
  if (el.searchClear) el.searchClear.hidden = false;
  suggestions.close();
  syncToolbar();
  renderList();
}

// ---- Interaktion ----
function bindEvents() {
  bindThemeToggle();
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
    suggestions.update();
  });
  suggestions = new Suggest(el.searchInput, $("searchSuggest"), { onPick: applySuggestion, onSubmit: () => searchRedraw.flush() });
  el.searchClear.addEventListener("click", () => {
    clearRow("search");
    el.searchInput.focus();
  });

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
  el.filterPanel.addEventListener("click", (e) => {
    const clear = e.target.closest("[data-clear]");
    if (clear) { clearRow(clear.dataset.clear); return; }
    const b = e.target.closest(".chip");
    if (!b) return;
    if (b.dataset.period) { setRange(b.dataset.period, currentRange().from); return; }
    if (b.dataset.near) { near.toggle(b.dataset.near); return; }
    if (b.dataset.category) toggleCategoryFilter(b.dataset.category);
    if (b.dataset.attr) toggleIn(state.attrsOn, b.dataset.attr);
    afterFilterChange(false);
  });
  document.addEventListener("keydown", (e) => {
    if (e.key === "Escape" && !el.filterPanel.hidden) toggleFilterPanel(false);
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
  new Swipe(el.viewDetail, {
    active: () => state.view === "detail" && state.byId.has(state.detailId),
    canGo: (dir) => {
      const n = detailNeighbours(state.byId.get(state.detailId));
      return Boolean(dir > 0 ? n.next : n.prev);
    },
    go: showNeighbour
  });
  new Swipe(el.viewList, {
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
      toggleStar(star);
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
  syncFilters();
  renderList();
  if (scrollTop) scrollToNow();
}
function resetFilters() {
  state.search = "";
  el.searchInput.value = "";
  state.categoriesOn.clear();
  state.attrsOn.clear();
  near.clear();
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
  syncToolbar();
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

// Zeitstatus der Karten jede Minute auffrischen (ohne zu scrollen).
// Läuft die Seite über Mitternacht, folgt auch die Datumsleiste dem neuen
// Tag (Beschriftung, frühestes Datum, Zurück-Knopf) - unabhängig davon,
// wann die Instanz zuletzt gebaut wurde.
let shownDay = todayISO();
function refreshTimeStates() {
  const today = todayISO();
  if (today !== shownDay) {
    shownDay = today;
    syncToolbar();
  }
  if ((state.view === "list" || state.view === "saved") && !document.hidden) renderList();
}

// ---- Liste ----

function renderList() {
  // Jeder andere Aufbau zeigt bereits die aktuelle Suche: der noch wartende
  // ist damit erledigt.
  if (searchRedraw.pending()) {
    searchRedraw.cancel();
    syncToolbar();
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
    $("nearOff").addEventListener("click", () => { near.clear(); afterFilterChange(); });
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
      next = nextEventAfterRange();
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

// ---- Orte ----
// Gepflegte Orte der Instanz (data/places.json): Sehenswürdigkeiten,
// Parks, Spielstätten … ohne Datum. build-site resolves each event's place
// (reference from the source, else the match terms) into ev.placeId.
function placeForEvent(ev) {
  return (ev.placeId && state.placeById.get(ev.placeId)) || null;
}
function placeMapUrl(p) {
  if (p.lat || p.lon) return `https://www.openstreetmap.org/?mlat=${p.lat}&mlon=${p.lon}#map=17/${p.lat}/${p.lon}`;
  return `https://www.openstreetmap.org/search?query=${encodeURIComponent(p.address || p.name)}`;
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
    mapSnippet(Number(p.lat), Number(p.lon), p.name) +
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
    if (ev.location.lat != null && ev.location.lng != null) map = mapSnippet(Number(ev.location.lat), Number(ev.location.lng), label);
    else if (place) map = mapSnippet(Number(place.lat), Number(place.lon), label);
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
    categoryLabel(ev.category) +
    `<h1 class="detail__title${ev.cancelled ? " is-cancelled" : ""}">${escapeHtml(ev.title)}</h1>` +
    eventImage(ev) +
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
  if (!cur || isSliding()) return;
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
  if (isSliding() || !canStepRange(dir)) { snapBack(el.viewList); return; }
  slide(el.viewList, dir, () => stepRange(dir));
}

// Der Backend-Fallback-Link zeigt auf diese Seite selbst (baseUrl/#id) -
// als "Zur Veranstaltung"-Button wäre das ein Link im Kreis.
function isSelfLink(url) {
  const base = (state.site.baseUrl || "").replace(/\/+$/, "");
  return (base && url.startsWith(base + "/#")) || url.startsWith("#");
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
      if (key === saved.key) {
        saved.clear();
        syncSavedCount();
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
        syncSavedCount();
        syncThemeToggle();
        renderSettings();
        toast(t("storage.cleared"));
      });
    }
  });
}

// ---- PWA ----
if ("serviceWorker" in navigator && (location.protocol === "https:" || location.hostname === "localhost")) {
  window.addEventListener("load", () => {
    navigator.serviceWorker.register("sw.js").catch((err) => console.warn("Service Worker:", err));
  });
}
