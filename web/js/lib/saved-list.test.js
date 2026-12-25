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
  { name: "root of a host", address: "https://musterstadt.test/js/state.js", key: "openlitfass:saved:/" },
  { name: "sub-path", address: "https://musterstadt.test/kiez/js/state.js", key: "openlitfass:saved:/kiez/" },
  { name: "another instance on the host", address: "https://musterstadt.test/dorf/js/state.js", key: "openlitfass:saved:/dorf/" }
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

// Two tabs, or a tab and the installed app, share one storage.
function twoLists(entries = {}) {
  const { data, storage } = fakeStorage(entries);
  return { a: new SavedList("k", () => storage), b: new SavedList("k", () => storage), data };
}

test("toggle keeps what another instance has saved", () => {
  const { a, b, data } = twoLists();
  a.toggle("x");
  b.toggle("y");
  assert.equal(data.get("k"), '["x","y"]');
  a.toggle("x");
  assert.equal(data.get("k"), '["y"]');
});

test("toggle does what this instance showed when the other was first", () => {
  const { a, b, data } = twoLists();
  a.toggle("x");
  // b still shows the event as not saved, so this saves it.
  assert.equal(b.toggle("x"), false);
  assert.equal(data.get("k"), '["x"]');
});

test("rename keeps what another instance has saved", () => {
  const { a, b, data } = twoLists({ k: '["old"]' });
  a.toggle("y");
  b.rename(new Map([["old", "new"]]));
  assert.equal(data.get("k"), '["y","new"]');
});

test("reload takes over changes and a removed entry, but not a broken one", () => {
  const { a, b, data } = twoLists();
  a.toggle("x");
  b.reload();
  assert.equal(b.has("x"), true);
  data.set("k", "{");
  b.reload();
  assert.equal(b.has("x"), true);
  data.delete("k");
  b.reload();
  assert.equal(b.has("x"), false);
});

test("a list that cannot be written is not replaced by the stored one", () => {
  const { storage } = fakeStorage({ k: '["old"]' });
  const full = { ...storage, setItem: () => { throw new Error("QuotaExceededError"); } };
  const list = new SavedList("k", () => full);
  list.toggle("a");
  list.toggle("b");
  assert.deepEqual([list.has("old"), list.has("a"), list.has("b")], [true, true, true]);
});
