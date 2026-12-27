/* openLitfass – shows the view for the address, see lib/route.js */
import { bindAddress, currentHash, currentRoute, eventAddress, replaceAddress } from "./address.js";
import { showList, syncSearchTarget } from "./filters.js";
import { t } from "./i18n.js";
import { DEFAULT_DAYS, periodStart } from "./lib/dates.js";
import { longDate } from "./lib/format.js";
import { decodeHash } from "./lib/route.js";
import { $, el, pageTitle, state } from "./state.js";
import { closeFilterSheet } from "./ui/filter-sheet.js";
import { focusShown, focusText, moveLostFocus } from "./ui/focus.js";
import { measureSticky, scrollToNow, scrollToTop } from "./ui/layout.js";
import { settleNavigation } from "./ui/navigation.js";
import { syncToolbar } from "./ui/toolbar.js";
import { renderAbout } from "./views/about.js";
import { renderDetail } from "./views/detail.js";
import { listStart, periodLabel } from "./views/list.js";
import { missingLabel, renderMissing } from "./views/missing.js";
import { renderPlace } from "./views/place.js";
import { renderPlaces } from "./views/places.js";

/** @typedef {import("./lib/route.js").View} View */
/** @typedef {"viewList" | "viewDetail" | "viewPlaces" | "viewPlace" | "viewAbout" | "viewMissing"} ViewElement */

// Only for their views, so exists() has found the event or place.
const shownEvent = () => /** @type {CalendarEvent} */ (state.byId.get(state.detailId));
const shownPlace = () => /** @type {Place} */ (state.placeById.get(state.placeId));

// Per view: its element, the entry of the navigation, how to draw it,
// its name in the title of the page.
/** @type {Record<View, { element: ViewElement, nav: string, render: () => void, label: () => string }>} */
const VIEWS = {
  list: { element: "viewList", nav: "list", render: showList, label: periodLabel },
  saved: { element: "viewList", nav: "saved", render: showList, label: () => t("list.savedHeading") },
  detail: {
    element: "viewDetail", nav: "list", render: () => renderDetail(shownEvent()),
    label: () => `${shownEvent().title} – ${longDate(shownEvent().date)}`
  },
  places: { element: "viewPlaces", nav: "places", render: renderPlaces, label: () => t("place.heading") },
  place: { element: "viewPlace", nav: "places", render: () => renderPlace(shownPlace()), label: () => shownPlace().name },
  about: { element: "viewAbout", nav: "about", render: renderAbout, label: () => t("about.label") },
  settings: { element: "viewAbout", nav: "about", render: renderAbout, label: () => t("settings.label") },
  missing: { element: "viewMissing", nav: "", render: renderMissing, label: missingLabel }
};

// False for links to events and places that are gone.
/** @param {ReturnType<typeof currentRoute>} target */
function exists({ view, id = "" }) {
  if (view === "detail") return state.byId.has(id);
  if (view === "place") return state.placeById.has(id);
  return view !== "places" || state.places.length > 0;
}

// Links with a former id of an event stay valid. An event from the inbox can
// have a date as its id; it goes before the day.
/** @returns {ReturnType<typeof currentRoute>} */
function currentTarget() {
  const target = currentRoute();
  if (target.period === "day" && state.byId.has(currentHash())) return { view: "detail", id: currentHash() };
  const id = target.view === "detail" ? state.aliasOf.get(currentHash()) : undefined;
  if (id === undefined) return target;
  replaceAddress(eventAddress(id));
  return { ...target, id };
}

/**
 * @param {View} view
 * @param {View} from
 */
function scrollFor(view, from) {
  if (view === "list" || view === "saved") {
    if (from !== "detail") scrollToNow();
  } else if (view === "settings") {
    measureSticky();
    $("settingsSection").scrollIntoView();
  } else if (view !== "places" || from !== "place") {
    scrollToTop();
  }
}

// "page" for the entry of the view itself, "true" when it only leads there.
/**
 * @param {View} view
 * @param {string} nav
 */
function markNavigation(view, nav) {
  for (const item of el.navItems) {
    const isActive = item.dataset.view === nav;
    item.classList.toggle("is-active", isActive);
    if (isActive) item.setAttribute("aria-current", nav === view ? "page" : "true");
    else item.removeAttribute("aria-current");
  }
}

// Link that opened the view the visitor comes back from.
/**
 * @param {View} view
 * @param {View} from
 */
function openerLink(view, from) {
  let hash = "";
  if (from === "detail" && (view === "list" || view === "saved")) hash = state.openedId;
  if (from === "place" && view === "places") hash = state.placeId;
  if (!hash) return undefined;
  const find = (/** @type {HTMLElement} */ root, /** @type {string} */ selector) => {
    const links = /** @type {NodeListOf<HTMLAnchorElement>} */ (root.querySelectorAll(selector));
    return [...links].find((link) => decodeHash(link.hash) === hash);
  };
  // An event in the strip has its card further up; the visitor goes on where it
  // left from, if the entry is still there.
  return (from === "detail" && state.openedFromStrip ? find(el.longStrip, ".long-strip__item") : undefined)
    ?? find(el[VIEWS[view].element], ".event-card");
}

// A keyboard or a screen reader goes on at the new content: at the heading, or
// after "back" at the link the visitor left from.
/**
 * @param {View} view
 * @param {View} from
 */
function moveFocus(view, from) {
  // Typing in the search field leads to the list of events or of places.
  if ((view === "list" || view === "places") && document.activeElement === el.searchInput) return;
  const link = openerLink(view, from);
  if (!link) {
    const heading = view === "settings" ? "#settingsHeading" : "h1";
    focusText(/** @type {HTMLElement} */ (el[VIEWS[view].element].querySelector(heading)));
    return;
  }
  focusShown(link);
}

let shown = ""; // view with its event or place, "" before the first one

/** Shows the view for the address, now and whenever it changes. */
export function bindRoute() {
  bindAddress(route);
  route();
}

/** Shows the view for the current address. */
export function route() {
  const target = currentTarget();
  const from = state.view;
  const view = exists(target) ? target.view : "missing";
  if (target.period) {
    state.period = target.period;
    state.anchor = target.day ? periodStart(target.period, target.day) : "";
    if (target.period === "period") {
      state.days = target.days ?? DEFAULT_DAYS;
      state.freeFrom = state.anchor;
    }
  }
  state.view = view;
  state.missing = target.view;
  if (view === "place") state.placeId = /** @type {string} */ (target.id);
  if (view === "detail") {
    state.detailId = /** @type {string} */ (target.id);
    if (from !== "detail") {
      state.detailFrom = from;
      state.openedId = state.detailId;
    }
  }

  const { element, nav, render, label } = VIEWS[view];
  for (const name of new Set(Object.values(VIEWS).map((v) => v.element))) el[name].hidden = name !== element;
  el.toolbar.hidden = view !== "list";
  el.footer.hidden = element === "viewAbout"; // the page ends with the same links
  el.filterSidebar.hidden = view !== "list";
  if (view !== "list") closeFilterSheet();
  syncSearchTarget();
  syncToolbar();
  markNavigation(view, nav);

  // Within the list a link leads from a week to one of its days.
  if (shown === "list" && view === "list") moveLostFocus(render, listStart);
  else render();
  document.title = pageTitle(label());
  scrollFor(view, from);
  // The first view belongs to loading the page: there the focus starts at the top.
  const current = view === "detail" || view === "place" || view === "missing" ? `${view}/${target.id}` : view;
  if (shown && shown !== current) moveFocus(view, from);
  shown = current;
  if (view !== "detail") state.cameFromList = false;
  if (view !== "place") state.cameFromPlaces = false;
  measureSticky();
  settleNavigation();
}
