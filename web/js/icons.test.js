// The templates of the static pages repeat icons of icons.js. Run with
// `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { ICON } from "./icons.js";

test("the icons in parts.html are those of icons.js", () => {
  const parts = fs.readFileSync(path.join(import.meta.dirname, "..", "templates", "parts.html"), "utf8");
  const icons = [...parts.matchAll(/\{\{define "icon-(\w+)"\}\}(.*?)\{\{end\}\}/g)]
    .map(([, name, markup]) => [name, [...markup.matchAll(/ d="([^"]+)"/g)].map((m) => m[1])])
    // Only in the navigation, which writes its icons itself in index.html, too.
    .filter(([name]) => name !== "about");

  assert.ok(icons.length > 10, "icons not found");
  for (const [name, paths] of icons) assert.deepEqual(paths, ICON[name], name);
});
