/* openLitfass – shows the view for the address, see lib/route.js */
import { showList } from "./filters.js";
import { periodStart } from "./lib/dates.js";
import { parseRoute } from "./lib/route.js";
import { el, state } from "./state.js";
import { toggleFilterPanel } from "./ui/filter-panel.js";
import { measureSticky, scrollToNow } from "./ui/layout.js";
import { syncToolbar } from "./ui/toolbar.js";
import { renderAbout } from "./views/about.js";
import { renderDetail } from "./views/detail.js";
import { renderPlace } from "./views/place.js";
import { renderPlaces } from "./views/places.js";
import { renderSettings } from "./views/settings.js";

// Per view: its element, the entry of the bottom navigation, how to draw it.
const VIEWS = {
  list: { element: "viewList", nav: "list", render: showList },
  saved: { element: "viewList", nav: "saved", render: showList },
  detail: { element: "viewDetail", nav: "list", render: () => renderDetail(state.byId.get(state.detailId)) },
  places: { element: "viewPlaces", nav: "places", render: renderPlaces },
  place: { element: "viewPlace", nav: "places", render: () => renderPlace(state.placeById.get(state.placeId)) },
  about: { element: "viewAbout", nav: "about", render: renderAbout },
  settings: { element: "viewSettings", nav: "about", render: renderSettings }
};

// Links to events and places that are gone lead to the list.
function exists({ view, id }) {
  if (view === "detail") return state.byId.has(id);
  if (view === "place") return state.placeById.has(id);
  return view !== "places" || state.places.length > 0;
}

// Links with a former id of an event stay valid.
function currentHash() {
  const hash = decodeURIComponent(location.hash.replace(/^#/, ""));
  const id = state.aliasOf.get(hash);
  if (id === undefined) return hash;
  history.replaceState(null, "", `#${encodeURIComponent(id)}`);
  return id;
}

function scrollFor(view, from) {
  if (view === "list" || view === "saved") {
    if (from !== "detail") scrollToNow();
  } else if (view !== "places" || from !== "place") {
    window.scrollTo({ top: 0 });
  }
}

/** Shows the view for the current address. */
export function route() {
  const target = parseRoute(currentHash());
  const from = state.view;
  const view = exists(target) ? target.view : "list";
  // Without a period in the address the last one stays.
  if (target.period) {
    state.period = target.period;
    state.anchor = periodStart(target.period, target.day);
  }
  state.view = view;
  if (view === "place") state.placeId = target.id;
  if (view === "detail") {
    state.detailId = target.id;
    if (from !== "detail") state.detailFrom = from;
  }

  const { element, nav, render } = VIEWS[view];
  for (const name of new Set(Object.values(VIEWS).map((v) => v.element))) el[name].hidden = name !== element;
  el.toolbar.hidden = view !== "list";
  if (view !== "list") toggleFilterPanel(false);
  syncToolbar();
  for (const item of el.navItems) item.classList.toggle("is-active", item.dataset.view === nav);

  render();
  scrollFor(view, from);
  if (view !== "detail") state.cameFromList = false;
  measureSticky();
}
