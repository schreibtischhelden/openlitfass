// main.js has no exports, so its text table is checked in the source: a key
// defined twice silently replaces the earlier text.
import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";

test("STR in main.js defines every key once", () => {
  const source = fs.readFileSync(path.join(import.meta.dirname, "main.js"), "utf8");
  const table = source.match(/^const STR = \{\n([\s\S]*?)\n\};/m);
  assert.ok(table, "STR table not found");
  const keys = [...table[1].matchAll(/^ {2}(\w+):/gm)].map((m) => m[1]);
  assert.ok(keys.length > 0, "no keys found");
  assert.deepEqual(keys.filter((k, i) => keys.indexOf(k) !== i), []);
});
