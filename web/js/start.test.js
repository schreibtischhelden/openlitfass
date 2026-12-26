// Unit tests for the classic scripts start.js and redirect.js, run against
// stubs of the page. Run with `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import vm from "node:vm";

const read = (name) => fs.readFileSync(path.join(import.meta.dirname, name), "utf8");

// Where the start page of a German site with an English version leads.
function visit({ languages = ["de-DE"], stored, agent = "Mozilla/5.0", search = "", hash = "", versions = "de= en=en/", storage } = {}) {
  let target;
  vm.runInNewContext(read("start.js"), {
    URLSearchParams,
    document: { currentScript: { dataset: { versions } } },
    navigator: { userAgent: agent, languages, language: languages[0] },
    localStorage: storage ?? { getItem: () => (stored === undefined ? null : stored) },
    location: { search, hash, replace: (url) => { target = url; } },
  });
  return target;
}

const choice = (language) => JSON.stringify({ language });
const [german, english] = ["events/", "en/events/"];

for (const [name, visitor, want] of [
  ["a preference for another offered language", { languages: ["en-US", "de"] }, english],
  ["the order of the preferences", { languages: ["de-AT", "en"] }, german],
  ["the first offered one of the preferences", { languages: ["fr", "en-GB"] }, english],
  ["no offered preference", { languages: ["fr", "nl"] }, german],
  ["a stored choice over the preferences", { languages: ["en"], stored: choice("de") }, german],
  ["a stored choice of another language", { languages: ["de"], stored: choice("en") }, english],
  ["a stored choice that is not offered", { languages: ["en"], stored: choice("fr") }, english],
  ["an empty choice", { languages: ["en"], stored: choice("") }, english],
  ["broken settings", { languages: ["en"], stored: "{" }, english],
  ["blocked storage", { languages: ["en"], storage: { getItem: () => { throw new Error("blocked"); } } }, english],
  ["a crawler", { languages: ["en-US"], agent: "Mozilla/5.0 (compatible; Googlebot/2.1)" }, german],
]) {
  test(`the start page respects ${name}`, () => assert.equal(visit(visitor), want));
}

for (const [hash, want] of [
  ["#tag/2026-12-23", "en/events/#2026-12-23"],
  ["#wochenende/2026-12-26", "en/weekend/#2026-12-26"],
  ["#woche/2026-12-23", "en/period/#2026-12-23"],
  ["#zeitraum/2027-06-11/3", "en/period/#2027-06-11/3"],
  ["#gemerkt", "en/saved/"],
  ["#ueber", "en/about/"],
  ["#einstellungen", "en/settings/"],
  ["#orte", "en/places/"],
  ["#ort/caf%C3%A9", "en/places/#caf%C3%A9"],
  ["#jazz-1a2b3c4d", "en/events/#jazz-1a2b3c4d"],
  ["#constructor", "en/events/#constructor"],
]) {
  test(`the former address ${hash} leads to its view`, () => assert.equal(visit({ languages: ["en"], hash }), want));
}

test("the start page of a language stays in it", () => {
  assert.equal(visit({ languages: ["de"], versions: "en=../en/", hash: "#gemerkt" }), "../en/saved/");
});

test("the start page keeps the query as it is", () => {
  assert.equal(visit({ search: "?utm_source=flyer&x" }), "events/?utm_source=flyer&x");
});

test("the former parameter of the search gets its new name", () => {
  assert.equal(visit({ search: "?suche=jazz%20am%20see&a=1" }), "events/?a=1&search=jazz+am+see");
});

test("a redirect page keeps the query and the part after #", () => {
  let target;
  vm.runInNewContext(read("redirect.js"), {
    document: { currentScript: { dataset: { to: "../en/places/" } } },
    location: { search: "?a=1", hash: "#hof", replace: (url) => { target = url; } },
  });

  assert.equal(target, "../en/places/?a=1#hof");
});
