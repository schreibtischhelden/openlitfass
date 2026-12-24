// Unit tests for lib/saved-list.js. Run with `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import { requestPersistence, SavedList, savedKeys } from "./saved-list.js";

function fakeStorage(entries) {
  const data = new Map(Object.entries(entries));
  const storage = {
    getItem: (k) => data.get(k) ?? null,
    setItem: (k, v) => { data.set(k, v); },
    removeItem: (k) => { data.delete(k); }
  };
  return { data, storage };
}

function setup(stored) {
  const { data, storage } = fakeStorage(stored === undefined ? {} : { k: stored });
  return { list: new SavedList("k", () => storage), stored: () => data.get("k") };
}

test("toggle saves and forgets an event", () => {
  const { list, stored } = setup('["a"]');
  list.toggle("b");
  assert.equal(stored(), '["a","b"]');
  list.toggle("a");
  assert.equal(stored(), '["b"]');
  assert.deepEqual([list.has("a"), list.has("b")], [false, true]);
});

test("rename follows a new id and writes only when something changed", () => {
  const { list, stored } = setup('[ "old", "b" ]');
  list.rename(new Map([["other", "x"]]));
  assert.equal(stored(), '[ "old", "b" ]');
  list.rename(new Map([["old", "new"]]));
  assert.equal(stored(), '["b","new"]');
});

test("count ignores events that are gone; clear empties the list", () => {
  const { list } = setup('["a","gone"]');
  assert.equal(list.count((id) => id === "a"), 1);
  list.clear();
  assert.equal(list.count(() => true), 0);
});

for (const broken of ["{", '"a"', "{}"]) {
  test(`stored ${broken} counts as an empty list`, () => assert.equal(setup(broken).list.count(() => true), 0));
}

test("blocked storage keeps the list for this page", () => {
  const list = new SavedList("k", () => { throw new Error("SecurityError"); });
  list.toggle("a");
  assert.equal(list.has("a"), true);
});

for (const { name, address, key } of [
  { name: "root of a host", address: "https://example.org/js/state.js", key: "openlitfass:saved:/" },
  { name: "sub-path", address: "https://example.org/kiez/js/state.js", key: "openlitfass:saved:/kiez/" },
  { name: "another instance on the host", address: "https://example.org/dorf/js/state.js", key: "openlitfass:saved:/dorf/" }
]) {
  test(`savedKeys: ${name}`, () => {
    assert.deepEqual(savedKeys(new URL("../", address)), { key, formerKeys: [`${key}index.html`] });
  });
}

function migrate(entries, patch = {}) {
  const { data, storage } = fakeStorage(entries);
  const list = new SavedList("k", () => Object.assign(storage, patch), ["old"]);
  return { list, entries: Object.fromEntries(data) };
}

for (const { name, before, after } of [
  { name: "moves a list that is only under the former key", before: { old: '["a"]' }, after: { k: '["a"]' } },
  { name: "merges both lists without doubles", before: { k: '["a","b"]', old: '["b","c"]' }, after: { k: '["a","b","c"]' } },
  { name: "replaces a broken list", before: { k: "{", old: '["a"]' }, after: { k: '["a"]' } },
  { name: "drops an empty former list without creating an entry", before: { old: "[]" }, after: {} },
  { name: "leaves a broken former entry alone", before: { k: '["a"]', old: "{" }, after: { k: '["a"]', old: "{" } },
  { name: "leaves other sites alone", before: { "k2": '["z"]' }, after: { "k2": '["z"]' } }
]) {
  test(`former key: ${name}`, () => assert.deepEqual(migrate(before).entries, after));
}

test("former key: stays when the merged list cannot be written", () => {
  const full = { setItem: () => { throw new Error("QuotaExceededError"); } };
  const { list, entries } = migrate({ old: '["a"]' }, full);
  assert.equal(list.has("a"), true);
  assert.deepEqual(entries, { old: '["a"]' });
});

test("toggle reports the first saved event only", () => {
  const { list } = setup();
  assert.deepEqual([list.toggle("a"), list.toggle("b")], [true, false]);
});

test("requestPersistence asks once per call and ignores a refusal or a missing API", async () => {
  let asked = 0;
  requestPersistence({ persist: async () => { asked += 1; throw new Error("refused"); } });
  requestPersistence({});
  requestPersistence(undefined);
  await new Promise(setImmediate);
  assert.equal(asked, 1);
});
