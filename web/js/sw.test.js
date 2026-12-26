// Unit tests for the routing in ../sw.js, run against stubs of the worker
// globals. Run with `node --test "web/js/*.test.js"` or `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import vm from "node:vm";

const source = fs.readFileSync(path.join(import.meta.dirname, "..", "sw.js"), "utf8");
const base = "https://musterstadt.test/kiez/";

// An answer of the network with this HTML.
const pageOf = (html = "") => ({ ok: true, redirected: false, clone: () => ({ text: async () => html }) });

// Dispatches a GET to the worker whose cache holds `entries` (URL → response)
// and reports the answer, the fetched requests and the renewed cache entries.
async function dispatch(url, { code = source, mode = "navigate", entries = {}, network = async () => pageOf() } = {}) {
  const fetched = [];
  const stored = [];
  const listeners = {};
  const urlOf = (req) => new URL(typeof req === "string" ? req : req.url, base).href;
  vm.runInNewContext(code, {
    URL,
    AbortSignal,
    Headers,
    Response,
    // Only the patience with a slow network uses it: over at once.
    setTimeout: (fn) => setImmediate(fn),
    self: { location: new URL("sw.js", base), addEventListener: (name, fn) => { listeners[name] = fn; } },
    caches: {
      match: async (req) => entries[urlOf(req).split("#")[0]],
      open: async () => ({ put: async (req) => { stored.push(urlOf(req)); } }),
    },
    fetch: async (req) => {
      fetched.push(urlOf(req));
      return network();
    },
  });
  let answer;
  const waits = [];
  listeners.fetch({
    request: { url, mode, method: "GET" },
    respondWith: (p) => { answer = p; },
    waitUntil: (p) => waits.push(p),
  });
  const response = await answer;
  // A hanging request keeps the worker busy; nothing to wait for here.
  await Promise.race([Promise.all(waits), new Promise((resolve) => { setTimeout(resolve, 20); })]);
  return { response, fetched, stored };
}

const startPage = { redirected: false };

for (const url of [base, base + "index.html", base + "index.html#top", base + "?utm_source=flyer", base + "index.html?a=1#top"]) {
  test(`a navigation to ${url} gets the cached start page and renews it`, async () => {
    // Act
    const { response, stored } = await dispatch(url, { entries: { [base]: startPage } });

    // Assert
    assert.equal(response, startPage);
    assert.deepEqual(stored.map((u) => u.split("#")[0]), [base]);
  });
}

test("a navigation to another index.html is not answered with the start page", async () => {
  // Act
  const { fetched, stored } = await dispatch(base + "termine/index.html", { entries: { [base]: startPage } });

  // Assert
  assert.deepEqual(fetched, [base + "termine/index.html"]);
  assert.deepEqual(stored, []);
});

for (const [build, html, kept] of [
  ["its own build", '<link href="css/style.0123456789.css">', [base]],
  ["a newer build", '<link href="css/style.9876543210.css">', []]
]) {
  test(`the renewal of the start page keeps a page of ${build} only if its files are precached`, async () => {
    // Arrange
    const code = source.replace('"css/style.css"', '"css/style.0123456789.css"');

    // Act
    const { stored } = await dispatch(base, { code, entries: { [base]: startPage }, network: async () => pageOf(html) });

    // Assert
    assert.deepEqual(stored, kept);
  });
}

test("a redirected response is never served for a navigation", async () => {
  // Act
  const { response, fetched } = await dispatch(base, { entries: { [base]: { redirected: true } } });

  // Assert
  assert.equal(response.ok, true);
  assert.deepEqual(fetched, [base, base]); // the answer and the renewal
});

const events = base + "data/events.json";
const olderCopy = () => new Response("older", { headers: { "Content-Type": "application/json" } });
const isMarked = (response) => response.headers.get("X-Openlitfass-Copy") === "1";

// A response of the network, with what the worker uses of it.
function answer(status) {
  const res = { ok: status < 400, status, arrayBuffer: async () => {}, clone: () => res };
  return res;
}

test("data comes from the network and renews the copy", async () => {
  // Arrange
  const res = answer(200);

  // Act: setImmediate comes after the promises, so the network is in time
  const { response, stored } = await dispatch(events, { mode: "cors", entries: { [events]: olderCopy() }, network: async () => res });

  // Assert
  assert.equal(response, res);
  assert.deepEqual(stored, [events]);
});

test("a server error does not replace the older data", async () => {
  // Act
  const { stored } = await dispatch(events, { mode: "cors", entries: { [events]: olderCopy() }, network: async () => answer(503) });

  // Assert
  assert.deepEqual(stored, []);
});

const failures = {
  "is gone": async () => { throw new TypeError("offline"); },
  "hangs": () => new Promise(() => {}),
  "hangs after the headers": async () => ({ ...answer(200), clone: () => ({ arrayBuffer: () => new Promise(() => {}) }) }),
};
for (const [name, network] of Object.entries(failures)) {
  test(`the older data answers when the network ${name}`, async () => {
    // Act
    const { response, stored } = await dispatch(events, { mode: "cors", entries: { [events]: olderCopy() }, network });

    // Assert
    assert.equal(await response.text(), "older");
    assert.ok(isMarked(response), "the page cannot tell that this is a copy");
    assert.equal(response.headers.get("Content-Type"), "application/json");
    assert.deepEqual(stored, []);
  });
}

test("without an older copy a slow answer still counts", async () => {
  // Arrange
  const res = answer(200);
  const network = () => new Promise((resolve) => { setTimeout(() => resolve(res), 10); });

  // Act
  const { response } = await dispatch(events, { mode: "cors", network });

  // Assert
  assert.equal(response, res);
});

test("without an older copy the error of the network reaches the page", async () => {
  await assert.rejects(dispatch(events, { mode: "cors", network: failures["is gone"] }), /offline/);
});

// Runs the install step with `respond` answering the data requests and
// returns the data files that end up in the data cache.
async function install(respond) {
  const stored = [];
  const listeners = {};
  vm.runInNewContext(source, {
    URL,
    AbortSignal,
    Request: class { constructor(url) { this.url = url; } },
    self: {
      location: new URL("sw.js", base),
      addEventListener: (name, fn) => { listeners[name] = fn; },
      skipWaiting: async () => {},
    },
    caches: {
      open: async (name) => ({
        addAll: async () => {},
        put: async (url) => { if (name === "openlitfass:/kiez/:data") stored.push(url); },
      }),
    },
    fetch: async (url) => respond(url),
  });
  let done;
  listeners.install({ waitUntil: (p) => { done = p; } });
  await done;
  return stored.sort();
}

// The data files js/data.js requests.
const appData = [...fs.readFileSync(path.join(import.meta.dirname, "data.js"), "utf8")
  .matchAll(/getJSON\("(data\/[^"]+)"\)/g)].map((m) => m[1]).sort();

test("install caches every data file the app loads", async () => {
  // Act
  const stored = await install(() => ({ ok: true }));

  // Assert
  assert.ok(appData.length > 0);
  assert.deepEqual(stored, appData);
});

test("install succeeds and keeps old data when a data request fails", async () => {
  // Act
  const stored = await install((url) => {
    if (url === "data/events.json") throw new TypeError("offline");
    return { ok: url !== "data/places.json" };
  });

  // Assert
  assert.deepEqual(stored, appData.filter((p) => !["data/events.json", "data/places.json"].includes(p)));
});

test("the start page is precached once, as ./", () => {
  const list = source.split("const SHELL = [")[1].split("];")[0];
  assert.match(list, /"\.\/"/);
  assert.doesNotMatch(list, /index\.html/);
});

test("the texts of another language are kept for the next time without a network", async () => {
  // Arrange
  const texts = base + "locales/en.json";
  const res = answer(200);

  // Act
  const online = await dispatch(texts, { mode: "cors", network: async () => res });
  const offline = await dispatch(texts, { mode: "cors", entries: { [texts]: olderCopy() }, network: failures["is gone"] });

  // Assert
  assert.equal(online.response, res);
  assert.deepEqual(online.stored, [texts]);
  assert.equal(await offline.response.text(), "older");
});

// build-site adds the start page and the app of each language.
const withEnglish = source
  .replace(`"favicon.svg"\n];`, `"favicon.svg",\n  "en/",\n  "en/events/"\n];`)
  .replace("const APP_PAGES = [];", 'const APP_PAGES = [["en/events/","en/weekend/","en/saved/"]];');

for (const [path, cached] of [
  ["en/", "en/"], ["en/index.html", "en/"], ["en/?utm_source=flyer", "en/"],
  ["en/events/", "en/events/"], ["en/weekend/#2026-12-26", "en/events/"], ["en/saved/index.html", "en/events/"]
]) {
  test(`a navigation to ${path} gets the cached page ${cached}`, async () => {
    // Act
    const { response, stored } = await dispatch(base + path, { code: withEnglish, entries: { [base + cached]: startPage } });

    // Assert
    assert.equal(response, startPage);
    assert.deepEqual(stored, [base + cached]);
  });
}

test("a static page below a view is not answered with the app", async () => {
  // Act
  const { fetched } = await dispatch(base + "en/events/2027-01/", { code: withEnglish, entries: { [base + "en/events/"]: startPage } });

  // Assert
  assert.deepEqual(fetched, [base + "en/events/2027-01/"]);
});

// Runs the activate step of a worker at `scope` with these caches and returns
// the ones it deletes.
async function activate(scope, keys) {
  const deleted = [];
  const listeners = {};
  vm.runInNewContext(source, {
    URL,
    self: {
      location: new URL("sw.js", scope),
      addEventListener: (name, fn) => { listeners[name] = fn; },
      clients: { claim: async () => {} },
    },
    caches: { keys: async () => keys, delete: async (key) => { deleted.push(key); } },
  });
  let done;
  listeners.activate({ waitUntil: (p) => { done = p; } });
  await done;
  return deleted;
}

const SITES = [
  "openlitfass-old", "openlitfass-data",
  "openlitfass:/kiez/:old", "openlitfass:/kiez/:data",
  "openlitfass:/dorf/:old", "openlitfass:/dorf/:data",
  "foreign",
];

test("a worker under a path deletes only the old caches of its own path", async () => {
  assert.deepEqual(await activate("https://musterstadt.test/kiez/", SITES), ["openlitfass:/kiez/:old"]);
});

test("a worker at the root leaves the caches of instances under paths", async () => {
  assert.deepEqual(await activate("https://musterstadt.test/", SITES), ["openlitfass-old"]);
});
