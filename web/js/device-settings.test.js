// Unit tests for device-settings.js: schema version, migration, downgrade.
// The migration runs once per visitor and cannot be repeated. Run with
// `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { compareSchema, DeviceSettings } from "./device-settings.js";

const KEY = "openlitfass:settings";

// Settings on a fake localStorage and a fake <html>.
function setup(entries = {}, env = {}) {
  const data = new Map(Object.entries(entries));
  const attributes = new Map();
  const storage = {
    get length() { return data.size; },
    key: (i) => [...data.keys()][i] ?? null,
    getItem: (k) => data.get(k) ?? null,
    setItem: (k, v) => { data.set(k, v); },
    removeItem: (k) => { data.delete(k); }
  };
  const root = {
    setAttribute: (k, v) => { attributes.set(k, v); },
    removeAttribute: (k) => { attributes.delete(k); }
  };
  const settings = new DeviceSettings({ storage: () => storage, root, ...env });
  return { settings, data, theme: () => attributes.get("data-theme"), stored: () => JSON.parse(data.get(KEY) ?? "null") };
}

test("compareSchema compares versions as numbers, then rev", () => {
  assert.ok(compareSchema({ v: "0.10.0" }, { v: "0.9.9" }) > 0);
  assert.ok(compareSchema({ v: "0.6.0", rev: 0 }, { v: "0.6.0", rev: 1 }) < 0);
  assert.equal(compareSchema({ v: "0.6.0" }, { v: "0.6.0-rc1", rev: 0 }), 0);
  assert.ok(compareSchema({}, { v: "0.0.1" }) < 0);
});

test("without stored data the defaults apply and nothing is written", () => {
  const { settings, data, theme } = setup();
  assert.deepEqual(["theme", "maps", "images"].map((n) => settings.get(n)), ["system", "click", "click"]);
  assert.equal(data.size, 0);
  assert.equal(theme(), undefined);
});

test("a stored theme is applied at once", () => {
  const { theme } = setup({ [KEY]: '{"v":"0.6.0","rev":0,"theme":"dark"}' });
  assert.equal(theme(), "dark");
});

test("set stores the value with the schema version; system removes the theme", () => {
  const { settings, stored, theme } = setup();
  settings.set("theme", "light");
  assert.deepEqual(stored(), { theme: "light", v: "0.6.0", rev: 0 });
  assert.equal(theme(), "light");
  settings.set("theme", "system");
  assert.equal(theme(), undefined);
});

test("set ignores unknown names and values", () => {
  const { settings, data } = setup();
  settings.set("theme", "pink");
  settings.set("constructor", "x");
  assert.equal(data.size, 0);
});

test("the theme key of 0.5 moves into the settings", () => {
  const { settings, data, stored } = setup({ "openlitfass:theme": "dark" });
  assert.equal(settings.get("theme"), "dark");
  assert.deepEqual(stored(), { theme: "dark", v: "0.6.0", rev: 0 });
  assert.equal(data.has("openlitfass:theme"), false);
});

test("an older stored state is migrated and unknown fields are kept", () => {
  const { stored } = setup({ [KEY]: '{"v":"0.5.0","maps":"off","later":1}' });
  assert.deepEqual(stored(), { v: "0.6.0", rev: 0, maps: "off", later: 1 });
});

test("a newer stored state is read but never written", () => {
  const newer = '{"v":"9.0.0","rev":0,"maps":"auto","theme":"neon"}';
  const { settings, data } = setup({ [KEY]: newer });
  assert.equal(settings.readOnly, true);
  assert.equal(settings.get("maps"), "auto");
  assert.equal(settings.get("theme"), "system");
  settings.set("maps", "off");
  assert.equal(data.get(KEY), newer);
});

for (const broken of ["{", "[]", '"x"', "null"]) {
  test(`broken data ${broken} gives the defaults and stays until the next change`, () => {
    const { settings, data, stored } = setup({ [KEY]: broken });
    assert.equal(settings.get("maps"), "click");
    assert.equal(data.get(KEY), broken);
    settings.set("maps", "off");
    assert.equal(stored().maps, "off");
  });
}

test("entries lists only this site's keys, sorted; remove leaves others alone", () => {
  const { settings, data } = setup({ other: "1", "openlitfass:saved:/": "[]", [KEY]: '{"v":"9.0.0","theme":"dark"}' });
  assert.deepEqual(settings.entries().map((e) => e.key), ["openlitfass:saved:/", KEY]);
  settings.remove("other");
  assert.equal(data.get("other"), "1");
  settings.remove(KEY);
  assert.equal(settings.readOnly, false);
  assert.equal(settings.get("theme"), "system");
});

test("clearAll removes entries, own caches and the worker", async () => {
  const deleted = [];
  let unregistered = 0;
  const { settings, data } = setup({ other: "1", [KEY]: "{}" }, {
    caches: { keys: async () => ["openlitfass-1", "openlitfass:/kiez/:2", "foreign"], delete: async (k) => { deleted.push(k); } },
    serviceWorker: { getRegistrations: async () => [{ unregister: async () => { unregistered++; } }] }
  });
  await settings.clearAll();
  assert.deepEqual([...data.keys()], ["other"]);
  assert.deepEqual(deleted, ["openlitfass-1", "openlitfass:/kiez/:2"]);
  assert.equal(unregistered, 1);
});

test("blocked storage gives the defaults and never throws", async () => {
  const settings = new DeviceSettings({ storage: () => { throw new Error("SecurityError"); } });
  settings.set("maps", "off");
  assert.equal(settings.get("maps"), "off"); // for this page only
  assert.deepEqual(settings.entries(), []);
  await settings.clearAll();
  assert.equal(settings.get("maps"), "click");
});

test("set keeps what another instance has stored", () => {
  const { settings: first, data, stored } = setup();
  const storage = { getItem: (k) => data.get(k) ?? null, setItem: (k, v) => { data.set(k, v); }, removeItem: (k) => { data.delete(k); } };
  const second = new DeviceSettings({ storage: () => storage });
  first.set("theme", "dark");
  second.set("maps", "off");
  assert.deepEqual([stored().theme, stored().maps], ["dark", "off"]);
});

test("every language with a catalogue can be chosen", () => {
  const { settings } = setup();
  const catalogues = fs.readdirSync(path.join(import.meta.dirname, "..", "locales")).map((f) => path.basename(f, ".json"));

  for (const language of catalogues.filter((c) => !c.includes("-"))) {
    settings.set("language", language);
    assert.equal(settings.get("language"), language);
  }
});
