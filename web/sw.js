/* openLitfass – Service Worker
   App-Shell (HTML/CSS/JS/Logo) cache-first, Daten (data/*.json)
   network-first mit Fallback auf die zuletzt geladene Version: die Seite
   startet offline und zeigt dann die letzten bekannten Termine.
   __BUILD_ID__ ersetzt build-site durch einen Hash über den Inhalt aller
   Dateien in SHELL (stampServiceWorker in backend/internal/site/site.go).
   Ohne Änderung an der Shell bleibt sw.js damit Byte für Byte gleich, und
   der Browser lädt nichts neu; jede Änderung ergibt einen neuen Cache.
   Der vorgerenderte Starttag in index.html zählt nicht zum Hash, ihn
   frischt refreshPage auf.
   build-site liest SHELL aus dieser Datei: nur Pfade in doppelten
   Anführungszeichen, keine Kommentare in der Liste. */
const CACHE = "openlitfass-__BUILD_ID__";
/* Eigener Cache für die Daten, damit sie einen neuen Shell-Cache
   überstehen. Das Präfix "openlitfass-" braucht js/device-settings.js zum Löschen. */
const DATA_CACHE = "openlitfass-data";
/* Die Daten, die js/main.js lädt (sw.test.js hält beide Listen gleich). Sie
   gehören nicht in SHELL: sonst gäbe jeder neue Datenstand einen neuen
   Shell-Cache. */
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
  "css/list.css",
  "css/views.css",
  "css/detail.css",
  "js/theme-init.js",
  "js/device-settings.js",
  "js/filters.js",
  "js/i18n.js",
  "js/icons.js",
  "js/lib/dates.js",
  "js/lib/distance.js",
  "js/lib/feeds.js",
  "js/lib/filter.js",
  "js/lib/format.js",
  "js/lib/hours.js",
  "js/lib/html.js",
  "js/lib/route.js",
  "js/lib/saved-list.js",
  "js/lib/search.js",
  "js/main.js",
  "js/paging.js",
  "js/router.js",
  "js/state.js",
  "js/static-page.js",
  "js/strings.de.js",
  "js/ui/cards.js",
  "js/ui/filter-panel.js",
  "js/ui/image.js",
  "js/ui/layout.js",
  "js/ui/map.js",
  "js/ui/markup.js",
  "js/ui/near.js",
  "js/ui/share-button.js",
  "js/ui/share.js",
  "js/ui/suggest.js",
  "js/ui/swipe.js",
  "js/ui/theme.js",
  "js/ui/toast.js",
  "js/ui/toolbar.js",
  "js/views/about.js",
  "js/views/detail.js",
  "js/views/list.js",
  "js/views/place.js",
  "js/views/places.js",
  "js/views/settings.js",
  "favicon.svg",
  "manifest.webmanifest"
];

/* cache: "no-cache" fragt beim Server nach, statt eine alte Datei aus dem
   HTTP-Cache zu übernehmen: sie bliebe sonst bis zur nächsten Änderung
   der Shell im neuen Cache. */
function loadShell() {
  return caches.open(CACHE)
    .then((c) => c.addAll(SHELL.map((path) => new Request(path, { cache: "no-cache" }))));
}

/* Beim ersten Besuch holt die Seite die Daten, bevor der Worker aktiv ist.
   Er lädt sie deshalb selbst; unveränderte beantwortet der Server dabei mit
   304. Jede Datei einzeln: eine fehlende (places.json ist optional) oder
   ein Fehler bricht die Installation nicht ab und lässt die alte Kopie
   stehen. */
function loadData() {
  return caches.open(DATA_CACHE).then((c) => Promise.all(DATA.map((path) =>
    fetch(path, { cache: "no-cache" })
      .then((res) => res.ok ? c.put(path, res) : undefined)
      .catch(() => {}))));
}

// The worker's own type of self; TypeScript only knows the shared one.
const worker = /** @type {ServiceWorkerGlobalScope} */ (/** @type {unknown} */ (self));

worker.addEventListener("install", (event) => {
  event.waitUntil(Promise.all([loadShell(), loadData()]).then(() => worker.skipWaiting()));
});

worker.addEventListener("activate", (event) => {
  event.waitUntil(
    caches.keys()
      .then((keys) => Promise.all(keys
        .filter((k) => k.startsWith("openlitfass-") && k !== CACHE && k !== DATA_CACHE)
        .map((k) => caches.delete(k))))
      .then(() => worker.clients.claim())
  );
});

/* Startseite im Hintergrund erneuern, damit der nächste Besuch nicht mit
   einem Tage alten Starttag beginnt. Offline bleibt die alte Kopie. */
/** @param {Request | string} req */
function refreshPage(req) {
  return fetch(req)
    .then((res) => {
      if (res.ok && !res.redirected) return caches.open(CACHE).then((c) => c.put(req, res));
    })
    .catch(() => {});
}

worker.addEventListener("fetch", (event) => {
  const req = event.request;
  if (req.method !== "GET") return;
  const url = new URL(req.url);
  if (url.origin !== self.location.origin) return;

  if (url.pathname.includes("/data/")) {
    event.respondWith(
      fetch(req)
        .then((res) => {
          // 404 merken (z. B. places.json entfernt), Serverfehler nicht:
          // sie würden die letzten bekannten Daten überschreiben.
          if (res.ok || res.status === 404) {
            const copy = res.clone();
            event.waitUntil(caches.open(DATA_CACHE).then((c) => c.put(req, copy)));
          }
          return res;
        })
        // Without a copy this resolves to nothing, which the browser reports
        // as a network error, like the failed fetch itself.
        .catch(() => /** @type {Promise<Response>} */ (caches.match(req)))
    );
    return;
  }

  /* „index.html“ und „./“ sind dieselbe Startseite, im Cache liegt nur „./“:
     serve leitet „index.html“ dorthin um, und eine umgeleitete Antwort lehnt
     der Browser für eine Navigation ab. */
  const navigation = req.mode === "navigate";
  const start = new URL("./", /** @type {string} */ (/** @type {unknown} */ (self.location))).href;
  url.hash = "";
  const page = navigation && url.href === start + "index.html" ? start : req;

  const cached = caches.match(page);
  event.respondWith(cached.then((hit) =>
    hit && !(navigation && hit.redirected) ? hit : fetch(req)));
  if (navigation) {
    event.waitUntil(cached.then((hit) => hit && refreshPage(page)));
  }
});
