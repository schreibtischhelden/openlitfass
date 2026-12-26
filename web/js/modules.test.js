// The browser loads each module by itself, so three lists have to follow the
// imports: the modulepreload links of the pages, SHELL in ../sw.js (offline
// start) and the entries themselves. Run with `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";

const web = path.join(import.meta.dirname, "..");
// The templates name hashed files with {{asset "…"}} (build-site).
const read = (file) => fs.readFileSync(path.join(web, file), "utf8").replace(/\{\{asset "([^"]+)"\}\}/g, "$1");

// Files a module imports, as paths below web/.
function importsOf(file) {
  const specifiers = [...read(file).matchAll(/^(?:import|export)\s(?:[^;"]*?\sfrom\s)?"([^"]+)";/gm)].map((m) => m[1]);
  return specifiers.map((s) => path.posix.join(path.posix.dirname(file), s));
}

// Every module the entries need, without the entries themselves.
function importChain(entries) {
  const seen = new Set();
  const queue = entries.flatMap(importsOf);
  while (queue.length) {
    const file = queue.pop();
    if (seen.has(file)) continue;
    seen.add(file);
    queue.push(...importsOf(file));
  }
  return [...seen].sort();
}

const linked = (html, pattern) => [...html.matchAll(pattern)].map((m) => m[1]).sort();
const entriesOf = (html) => linked(html, /<script type="module" src="(?:\{\{\.(?:Root|Assets)\}\})?(js\/[^"]+)">/g);
const preloadsOf = (html) => linked(html, /<link rel="modulepreload" href="(?:\{\{\.(?:Root|Assets)\}\})?(js\/[^"]+)">/g);
const shell = linked(read("sw.js").split("const SHELL = [")[1].split("];")[0], /"(js\/[^"]+)"/g);

const pages = ["index.html", "templates/layout.html", "templates/embed.html"];

// Classic scripts: they block rendering, or serve pages of the instances.
// language.js is precached on a site with several languages only (build-site).
const classic = ["js/error-language.js", "js/language.js", "js/redirect.js", "js/settings.js", "js/start.js", "js/theme-init.js"];

// The pages as build-site renders them without bundles (-bundle=false): the
// lists below follow those.
const unbundled = (page) => read(page).replace(/\{\{if \.Bundled\}\}[\s\S]*?\{\{else\}\}/g, "");

// With bundles (backend/internal/site/bundle.go) a page loads one of them.
for (const [page, bundle] of [["index.html", "app"], ["templates/layout.html", "static"], ["templates/embed.html", "embed"]]) {
  test(`${page} loads ${bundle}.bundle.js when the site is bundled`, () => {
    const bundled = [...read(page).matchAll(/\{\{if \.Bundled\}\}([\s\S]*?)\{\{else\}\}/g)].map((m) => m[1]);

    assert.deepEqual(entriesOf(bundled.join("")), [`js/${bundle}.bundle.js`]);
  });
}

for (const page of pages) {
  test(`${page} preloads exactly the import chain of its entries`, () => {
    // Arrange
    const html = unbundled(page);
    const entries = entriesOf(html);

    // Act
    // data.js has its own script element before the preloads.
    const chain = importChain(entries).filter((file) => file !== "js/data.js");

    // Assert
    assert.ok(entries.length > 0, "no module entry found");
    assert.deepEqual(preloadsOf(html), chain);
  });
}

test("the data is requested before the app and without waiting for a module", () => {
  // The first module entry runs first; an import would hold it up.
  const first = /<script type="module" src="(?:\{\{\.Assets\}\})?([^"]+)">/.exec(unbundled("index.html"))[1];

  assert.equal(first, "js/data.js");
  assert.deepEqual(importsOf(first), []);
});

for (const page of ["index.html", "templates/layout.html"]) {
  test(`${page} loads theme-init.js after the stylesheets, blocking`, () => {
    const html = read(page);
    const script = html.search(/<script src="(?:\{\{\.(?:Root|Assets)\}\})?js\/theme-init\.js"><\/script>/);

    assert.ok(script > html.lastIndexOf('<link rel="stylesheet"'));
    assert.ok(script < html.indexOf("</head>"));
  });
}

test("SHELL holds every module of the app and of the static pages", () => {
  // Arrange: the embed page registers no worker, so its entry stays out.
  const entries = ["index.html", "templates/layout.html"].flatMap((page) => entriesOf(unbundled(page)));

  // Act
  const needed = new Set([...entries, ...importChain(entries), "js/start.js", "js/theme-init.js"]);

  // Assert
  assert.deepEqual(shell, [...needed].sort());
});

test("every module is reachable from a page", () => {
  const entries = pages.flatMap((page) => entriesOf(unbundled(page)));
  const reachable = new Set([...entries, ...importChain(entries), ...classic]);
  const files = fs.readdirSync(path.join(web, "js"), { recursive: true })
    .map((f) => `js/${f.replaceAll("\\", "/")}`)
    .filter((f) => f.endsWith(".js") && !f.endsWith(".test.js"));

  assert.deepEqual(files.filter((f) => !reachable.has(f)), []);
});
