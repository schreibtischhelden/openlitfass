// Guards the rule of lib/html.js for every module: markup is written with the
// html tag and reaches the page only through its functions. Run with
// `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";

const files = fs.readdirSync(import.meta.dirname, { recursive: true })
  .map((file) => file.replaceAll("\\", "/"))
  .filter((file) => file.endsWith(".js") && !file.endsWith(".test.js"))
  .map((file) => ({ file, code: fs.readFileSync(path.join(import.meta.dirname, file), "utf8") }));

const SINK = /\.(?:innerHTML|outerHTML|srcdoc)\b|\b(?:insertAdjacentHTML|setHTMLUnsafe|parseHTMLUnsafe|createContextualFragment|parseFromString)\b|document\.write/;
const UNTAGGED = /(?<!\bhtml)`\s*<[a-z]|["']<[a-z][^"']*>/i;

// "file: line" of every line that matches.
function linesWith(pattern, found = files) {
  return found.flatMap(({ file, code }) => code.split("\n").filter((line) => pattern.test(line)).map((line) => `${file}: ${line.trim()}`));
}

test("only lib/html.js writes markup into the page", () => {
  const others = files.filter(({ file }) => file !== "lib/html.js");
  assert.ok(others.length > 30, "modules not found");
  assert.deepEqual(linesWith(SINK, others), []);
});

test("markup is written with the html tag", () => {
  assert.deepEqual(linesWith(UNTAGGED), []);
});

test("the patterns of this file find what they should", () => {
  const code = ["el.innerHTML = x;", "el.insertAdjacentHTML('beforeend', x);", "x = `<b>y</b>`;", "x = '<b>' + y;", "x = html`<b>y</b>`;", "@returns {Promise<string>}"].join("\n");
  const found = [{ file: "a.js", code }];
  assert.equal(linesWith(SINK, found).length, 2);
  assert.equal(linesWith(UNTAGGED, found).length, 2);
});
