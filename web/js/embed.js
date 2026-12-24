/* openLitfass – embeddable event list (embed.html)
   Filters and appearance come from the URL parameters of the embedding page:
     kategorie=Musik   (repeatable; a group includes its members)
     ort=<id>          (place from places.json, or part of the place name)
     tage=14           (only the next n days)
     anzahl=10         (at most n events)
     design=hell|dunkel|auto
     akzent=%23B4532A  (accent colour, #rgb or #rrggbb)
   The page reports its height to the embedding page with postMessage
   ({type: "openlitfass:height", height}), so that page can fit the iframe.
   With calendar feeds the footer shows a subscribe link: to the feed of the
   one filtered category or place, otherwise to all events.
   Nothing is stored and nothing is loaded later. */

const params = new URLSearchParams(location.search);

function applyDesign() {
  const root = document.documentElement;
  const design = params.get("design");
  if (design === "hell") root.setAttribute("data-theme", "light");
  else if (design === "dunkel") root.setAttribute("data-theme", "dark");

  const accent = (params.get("akzent") || "").trim().replace(/^#?/, "#");
  if (/^#([0-9a-f]{3}|[0-9a-f]{6})$/i.test(accent)) root.style.setProperty("--color-accent-500", accent);
}

/** @param {string} name */
function positive(name) {
  const n = parseInt(params.get(name) ?? "", 10);
  return n > 0 ? n : 0;
}

/** @param {Date} d */
function isoDate(d) {
  const pad = (/** @type {number} */ n) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

const cats = params.getAll("kategorie").map((c) => c.trim().toLowerCase()).filter(Boolean);
const place = (params.get("ort") || "").trim().toLowerCase();

// build-site sets data-kategorie, data-ort and data-ortname on every entry
// (templates/embed.html).
/** @param {HTMLElement} li */
function matches(li) {
  const { kategorie = "", ort = "", ortname = "" } = li.dataset;
  return (!cats.length || kategorie.toLowerCase().split("|").some((c) => cats.includes(c))) &&
    (!place || ort.toLowerCase() === place || ortname.toLowerCase().includes(place));
}

function filter() {
  const days = positive("tage");
  const limit = positive("anzahl") || Infinity;
  const now = new Date();
  const today = isoDate(now);
  const until = days ? isoDate(new Date(now.getFullYear(), now.getMonth(), now.getDate() + days)) : "";
  let shown = 0;
  for (const day of /** @type {NodeListOf<HTMLElement>} */ (document.querySelectorAll(".day-group"))) {
    const date = day.dataset.date ?? "";
    const inRange = date >= today && (!until || date < until);
    let inDay = 0;
    for (const li of /** @type {NodeListOf<HTMLElement>} */ (day.querySelectorAll("li"))) {
      const ok = inRange && shown < limit && matches(li);
      li.hidden = !ok;
      if (ok) { shown++; inDay++; }
    }
    day.hidden = inDay === 0;
  }
  /** @type {HTMLElement} */ (document.getElementById("embedEmpty")).hidden = shown > 0;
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
filter();
subscribeLink();
reportHeight();
if ("ResizeObserver" in window) new ResizeObserver(reportHeight).observe(document.body);
else /** @type {Window} */ (window).addEventListener("resize", reportHeight);
