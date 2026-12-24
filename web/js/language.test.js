// Unit tests for the classic scripts language.js and redirect.js, run against
// stubs of the page. Run with `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import vm from "node:vm";

const read = (name) => fs.readFileSync(path.join(import.meta.dirname, name), "utf8");

// Where the script of a German page with an English version leads; undefined: the visitor stays.
function visit({ languages = ["de-DE"], stored, agent = "Mozilla/5.0", search = "", hash = "", versions = "en=en/", storage } = {}) {
  let target;
  vm.runInNewContext(read("language.js"), {
    document: { currentScript: { dataset: { language: "de", versions } } },
    navigator: { userAgent: agent, languages, language: languages[0] },
    localStorage: storage ?? { getItem: () => (stored === undefined ? null : stored) },
    location: { search, hash, replace: (url) => { target = url; } },
  });
  return target;
}

const choice = (language) => JSON.stringify({ language });

const cases = [
  ["a preference for another offered language", { languages: ["en-US", "de"] }, "en/"],
  ["the order of the preferences", { languages: ["de-AT", "en"] }, undefined],
  ["the first offered one of the preferences", { languages: ["fr", "en-GB"] }, "en/"],
  ["no offered preference", { languages: ["fr", "nl"] }, undefined],
  ["a stored choice over the preferences", { languages: ["en"], stored: choice("de") }, undefined],
  ["a stored choice of another language", { languages: ["de"], stored: choice("en") }, "en/"],
  ["a stored choice that is not offered", { languages: ["en"], stored: choice("fr") }, "en/"],
  ["an empty choice", { languages: ["en"], stored: choice("") }, "en/"],
  ["broken settings", { languages: ["en"], stored: "{" }, "en/"],
  ["blocked storage", { languages: ["en"], storage: { getItem: () => { throw new Error("blocked"); } } }, "en/"],
  ["a crawler", { languages: ["en-US"], agent: "Mozilla/5.0 (compatible; Googlebot/2.1)" }, undefined],
];

for (const [name, visitor, want] of cases) {
  test(`detection respects ${name}`, () => {
    assert.equal(visit(visitor), want);
  });
}

test("detection keeps the query and the part after #", () => {
  assert.equal(visit({ languages: ["en"], versions: "en=../en/events/a.html", search: "?x=1", hash: "#gemerkt" }), "../en/events/a.html?x=1#gemerkt");
});

test("a redirect page keeps the query and the part after #", () => {
  let target;
  vm.runInNewContext(read("redirect.js"), {
    document: { currentScript: { dataset: { to: "../" } } },
    location: { search: "?kategorie=Musik", hash: "#ort/hof", replace: (url) => { target = url; } },
  });

  assert.equal(target, "../?kategorie=Musik#ort/hof");
});
