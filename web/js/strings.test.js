// app.js has no exports, so its text table is checked in the source: a key
// defined twice silently replaces the earlier text.
"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");

test("STR in app.js defines every key once", () => {
  const source = fs.readFileSync(path.join(__dirname, "app.js"), "utf8");
  const table = source.match(/const STR = \{\r?\n([\s\S]*?)\r?\n {2}\};/);
  assert.ok(table, "STR table not found");
  const keys = [...table[1].matchAll(/^ {4}(\w+):/gm)].map((m) => m[1]);
  assert.ok(keys.length > 0, "no keys found");
  assert.deepEqual(keys.filter((k, i) => keys.indexOf(k) !== i), []);
});
