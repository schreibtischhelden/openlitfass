/* openLitfass – service worker
   The app shell (HTML, CSS, JS, logo) comes from the cache, the data
   (data/*.json) from the network with the last loaded version as fallback: the
   page starts offline and then shows the last known events.
   build-site replaces __BUILD_ID__ with a hash over the content of all files
   in SHELL (stampServiceWorker in backend/internal/site/site.go). Without a
   change to the shell sw.js stays the same byte for byte and the browser loads
   nothing again; every change gives a new cache. The pre-rendered first day in
   index.html is not part of the hash, refreshPage keeps it up to date.
   build-site reads SHELL from this file: only paths in double quotes, no
   comments in the list. */
/* Instances under paths of one domain (musterstadt.example/calendar/) share the
   origin and so its caches: the names carry the path, and each worker touches
   only its own. A site at the root keeps the plain names. */
const SCOPE = new URL("./", self.location.href).pathname;
const PREFIX = SCOPE === "/" ? "openlitfass-" : `openlitfass:${SCOPE}:`;
const CACHE = `${PREFIX}__BUILD_ID__`;
/* The data has its own cache, so that it survives a new shell cache.
   js/device-settings.js deletes by the prefixes "openlitfass-" and
   "openlitfass:". */
const DATA_CACHE = `${PREFIX}data`;
/* The data js/data.js requests (sw.test.js keeps both lists equal). Not part of
   SHELL, or new data would give a new shell cache every time. */
const DATA = [
  "data/events.json",
  "data/categories.json",
  "data/sources.json",
  "data/site.json",
  "data/places.json"
];
const SHELL = [
  "./",
  "css/tokens.css",
  "css/theme.css",
  "css/style.css",
  "css/toolbar.css",
  "css/filters.css",
  "css/list.css",
  "css/views.css",
  "css/detail.css",
  "js/start.js",
  "js/theme-init.js",
  "js/address.js",
  "js/data.js",
  "js/device-settings.js",
  "js/filters.js",
  "js/i18n.js",
  "js/icons.js",
  "js/lib/commands.js",
  "js/lib/date-bar.js",
  "js/lib/dates.js",
  "js/lib/distance.js",
  "js/lib/feeds.js",
  "js/lib/filter.js",
  "js/lib/format.js",
  "js/lib/hours.js",
  "js/lib/html.js",
  "js/lib/map-border.js",
  "js/lib/map-source.js",
  "js/lib/map-tiles.js",
  "js/lib/places.js",
  "js/lib/route.js",
  "js/lib/saved-list.js",
  "js/lib/search.js",
  "js/lib/site-path.js",
  "js/lib/translations.js",
  "js/lib/week.js",
  "js/lib/strip.js",
  "js/main.js",
  "js/paging.js",
  "js/router.js",
  "js/state.js",
  "js/static-frame.js",
  "js/static-page.js",
  "js/ui/active-filters.js",
  "js/ui/cards.js",
  "js/ui/command-suggestions.js",
  "js/ui/date-bar.js",
  "js/ui/dialog.js",
  "js/ui/event-suggestions.js",
  "js/ui/filter-panel.js",
  "js/ui/filter-sheet.js",
  "js/ui/focus.js",
  "js/ui/image.js",
  "js/ui/language-menu.js",
  "js/ui/layout.js",
  "js/ui/links.js",
  "js/ui/map-layers.js",
  "js/ui/map-view.js",
  "js/ui/map.js",
  "js/ui/markup.js",
  "js/ui/message.js",
  "js/ui/navigation.js",
  "js/ui/near.js",
  "js/ui/places-map.js",
  "js/ui/share-button.js",
  "js/ui/share.js",
  "js/ui/strip.js",
  "js/ui/suggest.js",
  "js/ui/swipe.js",
  "js/ui/theme.js",
  "js/ui/toast.js",
  "js/ui/toolbar.js",
  "js/views/about.js",
  "js/views/detail.js",
  "js/views/empty-list.js",
  "js/views/list.js",
  "js/views/missing.js",
  "js/views/place.js",
  "js/views/places.js",
  "js/views/settings.js",
  "favicon.svg"
];
/* Filled by build-site: for each language the addresses of the app, one per
   view. They all show the same app, so only the first is in SHELL. */
/** @type {string[][]} */
const APP_PAGES = [];

/* How long a page waits for new data when there is an older copy. A slow
   connection usually makes it in this time, a hanging one never does. */
const PATIENCE_MS = 4000;
/* Ends a request on a dead connection. js/data.js gives up at the same time. */
const NETWORK_TIMEOUT_MS = 30000;

/* cache: "no-cache" asks the server instead of taking an old file from the
   HTTP cache, which would stay in the new cache until the next change of the
   shell. */
function loadShell() {
  return caches.open(CACHE)
    .then((c) => c.addAll(SHELL.map((path) => new Request(path, { cache: "no-cache" }))));
}

/* On the first visit the page loads the data before the worker is active, so
   the worker loads it itself; the server answers unchanged files with 304. One
   by one: a missing file (places.json is optional) or an error does not stop
   the installation and keeps the old copy. */
function loadData() {
  return caches.open(DATA_CACHE).then((c) => Promise.all(DATA.map((path) =>
    fetch(path, { cache: "no-cache", signal: AbortSignal.timeout(NETWORK_TIMEOUT_MS) })
      .then((res) => res.ok ? c.put(path, res) : undefined)
      .catch(() => {}))));
}

/* The new worker takes over at once instead of waiting until every page is
   closed: an installed app is rarely closed, and visitors would keep the old
   version for days. Open pages keep working, because they load all their
   modules at the start and nothing from the shell later. Whoever adds a
   dynamic import() has to reconsider this. */
// The worker's own type of self; TypeScript only knows the shared one.
const worker = /** @type {ServiceWorkerGlobalScope} */ (/** @type {unknown} */ (self));

worker.addEventListener("install", (event) => {
  event.waitUntil(Promise.all([loadShell(), loadData()]).then(() => worker.skipWaiting()));
});

worker.addEventListener("activate", (event) => {
  event.waitUntil(
    caches.keys()
      .then((keys) => Promise.all(keys
        .filter((k) => k.startsWith(PREFIX) && k !== CACHE && k !== DATA_CACHE)
        .map((k) => caches.delete(k))))
      .then(() => worker.clients.claim())
  );
});

/* A page of a newer build names files this cache does not have: kept, it
   would be broken without a network. The next worker brings both. */
/**
 * @param {Response} res
 * @param {Request | string} req
 */
async function ofThisBuild(res, req) {
  const base = new URL(typeof req === "string" ? req : req.url, self.location.href);
  const own = new Set(SHELL.map((path) => new URL(path, self.location.href).href));
  const hashed = / (?:src|href)="([^"]*\.[0-9a-f]{10}\.(?:css|js))"/g;
  return [...(await res.clone().text()).matchAll(hashed)]
    .every(([, ref]) => own.has(new URL(ref, base).href));
}

/* Renews the start page in the background, so that the next visit does not
   begin with a first day from days ago. Offline the old copy stays. */
/** @param {Request | string} req */
function refreshPage(req) {
  return fetch(req)
    .then(async (res) => {
      if (res.ok && !res.redirected && await ofThisBuild(res, req)) {
        await (await caches.open(CACHE)).put(req, res);
      }
    })
    .catch(() => {});
}

/* Resolves only when the whole body is here: a connection can also hang after
   the headers. */
/** @param {Request} req */
async function loadFresh(req) {
  const res = await fetch(req, { signal: AbortSignal.timeout(NETWORK_TIMEOUT_MS) });
  await res.clone().arrayBuffer();
  return res;
}

/* Keeps a 404 (e.g. places.json removed) but no server error, which would
   overwrite the last known data. */
/**
 * @param {Request} req
 * @param {Response} res
 */
async function keepData(req, res) {
  if (!res.ok && res.status !== 404) return;
  const copy = res.clone();
  await (await caches.open(DATA_CACHE)).put(req, copy);
}

/* The older copy, marked so that the page can say that it is one (js/data.js). */
/** @param {Request} req */
async function olderCopy(req) {
  const copy = await caches.match(req, { cacheName: DATA_CACHE });
  if (!copy) return undefined;
  const headers = new Headers(copy.headers);
  headers.set("X-Openlitfass-Copy", "1");
  return new Response(copy.body, { status: copy.status, statusText: copy.statusText, headers });
}

/* New data, or the older copy when the network fails or takes too long. The
   request goes on in that case, so the next visit has the new data. */
/** @param {FetchEvent} event */
function answerData(event) {
  const req = event.request;
  const fresh = loadFresh(req);
  event.waitUntil(fresh.then((res) => keepData(req, res)).catch(() => {}));
  const older = olderCopy(req);
  const late = new Promise((resolve) => { setTimeout(resolve, PATIENCE_MS); })
    .then(() => older)
    .then((copy) => copy ?? fresh);
  const orOlder = fresh.catch(async (err) => {
    const copy = await older;
    if (copy) return copy;
    throw err;
  });
  return Promise.race([orOlder, late]);
}

/* The start pages lead on: "./" and, added by build-site, one per language
   ("en/"). The app answers at every address of its views. "index.html" and the
   directory are the same page, also with a query (a link with a campaign
   parameter, the start address of an installed app). Only the directory is in the cache: serve redirects "index.html" there, and
   the browser refuses a redirected response for a navigation. */
const START_PAGES = SHELL.filter((path) => path.endsWith("/"));

/**
 * @param {URL} url
 * @returns {string | undefined} The address the page of url is cached as.
 */
function cachedPageOf(url) {
  const worker = /** @type {string} */ (/** @type {unknown} */ (self.location));
  const isAt = (/** @type {string} */ path) => {
    const { pathname } = new URL(path, worker);
    return url.pathname === pathname || url.pathname === `${pathname}index.html`;
  };
  const page = START_PAGES.find(isAt) ?? APP_PAGES.find((views) => views.some(isAt))?.[0];
  return page && new URL(page, worker).href;
}

worker.addEventListener("fetch", (event) => {
  const req = event.request;
  if (req.method !== "GET") return;
  const url = new URL(req.url);
  if (url.origin !== self.location.origin) return;

  // A catalogue is no part of SHELL: the page holds the texts of its own
  // language, and nobody needs the others before choosing one.
  if (url.pathname.includes("/data/") || url.pathname.includes("/locales/")) {
    event.respondWith(answerData(event));
    return;
  }

  const navigation = req.mode === "navigate";
  const page = (navigation && cachedPageOf(url)) || req;

  const cached = caches.match(page, { cacheName: CACHE });
  event.respondWith(cached.then((hit) =>
    hit && !(navigation && hit.redirected) ? hit : fetch(req)));
  if (navigation) {
    event.waitUntil(cached.then((hit) => hit && refreshPage(page)));
  }
});
