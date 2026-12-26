/* openLitfass – requests the data of the app, see main.js
   An entry of its own in index.html without imports: it runs as soon as it is
   here, while the modules of main.js are still loading. A preload link would
   do the same with less, but WebKit does not reuse it for fetch() and loads
   the data twice. */

// Ends a request on a dead connection, so that the message about the failed
// load appears. Long enough for the events on a very slow one; with an older
// copy sw.js answers much earlier.
const TIMEOUT_MS = 30 * 1000;

// The way from the page of a view (events/, de/events/) to the root, where the data is.
const ROOT = document.documentElement.dataset.root || "";

/** Paths of the files that sw.js answered with an older copy. */
export const olderCopies = new Set();

/** @param {string} path */
async function getJSON(path) {
  const res = await fetch(ROOT + path, { signal: AbortSignal.timeout(TIMEOUT_MS) });
  if (!res.ok) throw new Error(`${path}: ${res.status}`, { cause: res.status });
  if (res.headers.has("X-Openlitfass-Copy")) olderCopies.add(path);
  return res.json();
}

// The language build-site has translations of the content for; only its pages
// name it, so nobody else loads the file.
const translations = document.documentElement.dataset.translations;

/** The outcome of every request; a failed one does not affect the others. */
export const data = Promise.allSettled([
  getJSON("data/events.json"),
  getJSON("data/categories.json"),
  getJSON("data/sources.json"),
  getJSON("data/site.json"),
  getJSON("data/places.json"),
  translations ? getJSON(`data/translations.${translations}.json`) : null
]);
