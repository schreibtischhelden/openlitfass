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
   überstehen. Das Präfix "openlitfass-" braucht js/settings.js zum Löschen. */
const DATA_CACHE = "openlitfass-data";
const SHELL = [
  "./",
  "css/tokens.css",
  "css/theme.css",
  "css/style.css",
  "js/theme-init.js",
  "js/settings.js",
  "js/map.js",
  "js/image.js",
  "js/distance.js",
  "js/price.js",
  "js/search.js",
  "js/app.js",
  "favicon.svg",
  "manifest.webmanifest"
];

/* cache: "no-cache" fragt beim Server nach, statt eine alte Datei aus dem
   HTTP-Cache zu übernehmen: sie bliebe sonst bis zur nächsten Änderung
   der Shell im neuen Cache. */
self.addEventListener("install", (event) => {
  event.waitUntil(
    caches.open(CACHE)
      .then((c) => c.addAll(SHELL.map((path) => new Request(path, { cache: "no-cache" }))))
      .then(() => self.skipWaiting())
  );
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches.keys()
      .then((keys) => Promise.all(keys
        .filter((k) => k.startsWith("openlitfass-") && k !== CACHE && k !== DATA_CACHE)
        .map((k) => caches.delete(k))))
      .then(() => self.clients.claim())
  );
});

/* Startseite im Hintergrund erneuern, damit der nächste Besuch nicht mit
   einem Tage alten Starttag beginnt. Offline bleibt die alte Kopie. */
function refreshPage(req) {
  return fetch(req)
    .then((res) => {
      if (res.ok && !res.redirected) return caches.open(CACHE).then((c) => c.put(req, res));
    })
    .catch(() => {});
}

self.addEventListener("fetch", (event) => {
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
        .catch(() => caches.match(req))
    );
    return;
  }

  /* „index.html“ und „./“ sind dieselbe Startseite, im Cache liegt nur „./“:
     serve leitet „index.html“ dorthin um, und eine umgeleitete Antwort lehnt
     der Browser für eine Navigation ab. */
  const navigation = req.mode === "navigate";
  const start = new URL("./", self.location).href;
  url.hash = "";
  const page = navigation && url.href === start + "index.html" ? start : req;

  const cached = caches.match(page);
  event.respondWith(cached.then((hit) =>
    hit && !(navigation && hit.redirected) ? hit : fetch(req)));
  if (navigation) {
    event.waitUntil(cached.then((hit) => hit && refreshPage(page)));
  }
});
