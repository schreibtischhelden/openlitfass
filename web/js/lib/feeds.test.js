// Unit tests for lib/feeds.js. Run with `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import { eventIcsPath, placeFeedPath, subscribeOptions } from "./feeds.js";

const feeds = { all: "kalender/alle.ics", events: "kalender/termine/", places: "kalender/orte/", categories: { Musik: "kalender/musik.ics" } };

test("paths are built from the directory and the id", () => {
  assert.equal(eventIcsPath(feeds, "jazz-1a2b"), "kalender/termine/jazz-1a2b.ics");
  assert.equal(placeFeedPath(feeds, "hof"), "kalender/orte/hof.ics");
});

test("no path without feeds, without a directory or for an unsafe id", () => {
  assert.equal(eventIcsPath(null, "jazz"), "");
  assert.equal(placeFeedPath({ all: "x" }, "hof"), "");
  for (const id of ["../x", "a/b", "", undefined, "-x", "a".repeat(152)]) assert.equal(eventIcsPath(feeds, id), "");
});

test("subscribeOptions offers the feed of the one chosen category first", () => {
  const all = { label: "Alle", path: feeds.all };
  assert.deepEqual(subscribeOptions(feeds, new Set(["Musik"]), "Alle"), [{ label: "Musik", path: "kalender/musik.ics" }, all]);
  for (const chosen of [[], ["Musik", "Kunst"], ["Kunst"], ["constructor"]]) {
    assert.deepEqual(subscribeOptions(feeds, new Set(chosen), "Alle"), [all]);
  }
  assert.deepEqual(subscribeOptions(undefined, new Set(), "Alle"), []);
});
