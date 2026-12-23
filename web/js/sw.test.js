// Unit tests for the routing in ../sw.js, run against stubs of the worker
// globals. Run with `node --test "web/js/*.test.js"` or `scripts/check.sh js`.
"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const source = fs.readFileSync(path.join(__dirname, "..", "sw.js"), "utf8");
const base = "https://example.org/kiez/";

// Dispatches a GET to the worker whose cache holds `entries` (URL → response)
// and reports the answer, the fetched requests and the renewed cache entries.
async function dispatch(url, { mode = "navigate", entries = {} } = {}) {
  const fetched = [];
  const stored = [];
  const listeners = {};
  const urlOf = (req) => new URL(typeof req === "string" ? req : req.url, base).href;
  vm.runInNewContext(source, {
    URL,
    self: { location: new URL("sw.js", base), addEventListener: (name, fn) => { listeners[name] = fn; } },
    caches: {
      match: async (req) => entries[urlOf(req).split("#")[0]],
      open: async () => ({ put: async (req) => { stored.push(urlOf(req)); } }),
    },
    fetch: async (req) => {
      fetched.push(urlOf(req));
      return { ok: true, redirected: false };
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
  await Promise.all(waits);
  return { response, fetched, stored };
}

const startPage = { redirected: false };

for (const url of [base, base + "index.html", base + "index.html#top"]) {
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

test("a redirected response is never served for a navigation", async () => {
  // Act
  const { response, fetched } = await dispatch(base, { entries: { [base]: { redirected: true } } });

  // Assert
  assert.equal(response.ok, true);
  assert.deepEqual(fetched, [base, base]); // the answer and the renewal
});

// Runs the install step with `respond` answering the data requests and
// returns the data files that end up in the data cache.
async function install(respond) {
  const stored = [];
  const listeners = {};
  vm.runInNewContext(source, {
    URL,
    Request: class { constructor(url) { this.url = url; } },
    self: {
      location: new URL("sw.js", base),
      addEventListener: (name, fn) => { listeners[name] = fn; },
      skipWaiting: async () => {},
    },
    caches: {
      open: async (name) => ({
        addAll: async () => {},
        put: async (url) => { if (name === "openlitfass-data") stored.push(url); },
      }),
    },
    fetch: async (url) => respond(url),
  });
  let done;
  listeners.install({ waitUntil: (p) => { done = p; } });
  await done;
  return stored.sort();
}

// The data files js/app.js requests.
const appData = [...fs.readFileSync(path.join(__dirname, "app.js"), "utf8")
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
