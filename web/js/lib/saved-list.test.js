// Unit tests for lib/saved-list.js. Run with `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import { SavedList } from "./saved-list.js";

function setup(stored) {
  const data = new Map(stored === undefined ? [] : [["k", stored]]);
  const storage = { getItem: (k) => data.get(k) ?? null, setItem: (k, v) => { data.set(k, v); } };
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
