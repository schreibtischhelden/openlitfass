/* openLitfass – embeddable event list (embed.html)
   Filters and appearance come from the URL parameters of the embedding page:
     kategorie=Musik   (repeatable; a group includes its members)
     ort=<id>          (place from places.json, or part of the place name)
     beginn=2027-06-11 (first day, otherwise today)
     tage=14           (only n days from the first one)
     anzahl=10         (at most n events)
     design=hell|dunkel|auto
     akzent=%23B4532A  (accent colour, #rgb or #rrggbb)
   The page reports its height to the embedding page with postMessage
   ({type: "openlitfass:height", height}), so that page can fit the iframe.
   With calendar feeds the footer shows a subscribe link: to the feed of the
   one filtered category or place, otherwise to all events.
   "Today" is the day in the time zone of the instance (data-timezone, written
   by build-site), not on the device. Nothing is stored. The page holds the
   days that come next; only when beginn and tage go beyond them, the later
   ones are loaded from embed-later.html. */

import { dayRange, inRange, matches, needsLater, parseOptions } from "./lib/embed.js";
import { loadPage } from "./lib/html.js";

const params = new URLSearchParams(location.search);

function applyDesign() {
  const root = document.documentElement;
  const design = params.get("design");
  if (design === "hell") root.setAttribute("data-theme", "light");
  else if (design === "dunkel") root.setAttribute("data-theme", "dark");

  const accent = (params.get("akzent") || "").trim().replace(/^#?/, "#");
  if (/^#([0-9a-f]{3}|[0-9a-f]{6})$/i.test(accent)) root.style.setProperty("--color-accent-500", accent);
}

const options = parseOptions(params);
const { categories: cats, place } = options;

// build-site sets data-timezone and data-later on the list and data-kategorie,
// data-ort and data-ortname on every entry (templates/embed.html).
const list = /** @type {HTMLElement} */ (document.querySelector("main"));
const emptyMessage = /** @type {HTMLElement} */ (document.getElementById("embedEmpty"));
const errorMessage = document.getElementById("embedError"); // only with later days
const range = dayRange(options, list.dataset.timezone ?? "");

/** @returns {number} Events shown. */
function filter() {
  let shown = 0;
  for (const day of /** @type {NodeListOf<HTMLElement>} */ (document.querySelectorAll(".day-group"))) {
    const dayInRange = inRange(day.dataset.date ?? "", range);
    let inDay = 0;
    for (const li of /** @type {NodeListOf<HTMLElement>} */ (day.querySelectorAll("li"))) {
      const ok = dayInRange && shown < options.limit && matches(options, li.dataset);
      li.hidden = !ok;
      if (ok) { shown++; inDay++; }
    }
    day.hidden = inDay === 0;
  }
  emptyMessage.hidden = shown > 0;
  return shown;
}

// The later days are a page made from the same template by the same build.
async function addLaterDays() {
  const page = await loadPage("embed-later.html");
  for (const day of page.querySelectorAll(".day-group")) emptyMessage.before(document.importNode(day, true));
}

async function showEvents() {
  if (filter() >= options.limit || !needsLater(options, range, list.dataset.later ?? "")) return;
  emptyMessage.hidden = true;
  if (errorMessage) errorMessage.hidden = true;
  try {
    await addLaterDays();
    filter();
  } catch (err) {
    console.warn(err);
    if (errorMessage) errorMessage.hidden = false;
  }
}

function bindRetry() {
  document.getElementById("embedRetry")?.addEventListener("click", async () => {
    await showEvents();
    subscribeLink();
    // The button may be gone: the focus goes on at the list, or back to it.
    const next = errorMessage?.hidden ? list : document.getElementById("embedRetry");
    if (next === list) list.tabIndex = -1;
    next?.focus({ preventScroll: true });
  });
}

// Path of the feed for exactly one category or one place, or "".
/** @param {HTMLElement} link */
function feedPath(link) {
  if (cats.length === 1 && !place) {
    let byName = /** @type {Record<string, string>} */ ({});
    try { byName = JSON.parse(link.dataset.kategorien || "{}"); } catch { /* no feeds per category */ }
    return Object.hasOwn(byName, cats[0]) ? byName[cats[0]] : "";
  }
  if (place && !cats.length && link.dataset.orte) {
    // Only a place id has a feed, a part of the name does not.
    const items = [.../** @type {NodeListOf<HTMLElement>} */ (document.querySelectorAll("li[data-ort]"))];
    const id = items.find((item) => item.dataset.ort?.toLowerCase() === place)?.dataset.ort;
    if (id && /^[A-Za-z0-9][A-Za-z0-9_-]{0,150}$/.test(id)) return `${link.dataset.orte}${id}.ics`;
  }
  return "";
}

function subscribeLink() {
  const link = /** @type {HTMLAnchorElement | null} */ (document.getElementById("embedSubscribe"));
  if (!link) return;
  const path = feedPath(link);
  if (path) link.textContent = link.dataset.filteredLabel ?? "";
  link.href = new URL(path || /** @type {string} */ (link.getAttribute("href")), location.href).href.replace(/^https?:/i, "webcal:");
}

// Measures the content (body), not the document: scrollHeight is never
// smaller than the iframe itself, so a height once reported too large would
// stay.
let reported = 0;
function reportHeight() {
  if (window.parent === window) return;
  const height = Math.ceil(document.body.getBoundingClientRect().height);
  if (height === reported) return;
  reported = height;
  // Only the height, no content: any embedding page may read it.
  window.parent.postMessage({ type: "openlitfass:height", height }, "*");
}

applyDesign();
bindRetry();
const eventsShown = showEvents();
subscribeLink();
reportHeight();
if ("ResizeObserver" in window) new ResizeObserver(reportHeight).observe(document.body);
else /** @type {Window} */ (window).addEventListener("resize", reportHeight);
// A place may have events on the later days only.
eventsShown.then(subscribeLink);
