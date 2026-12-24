// Unit tests for i18n.js and the catalogue. Run with `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { createTranslator, pickLanguage } from "./i18n.js";
import { DE } from "./strings.de.js";

const sources = fs.readdirSync(import.meta.dirname, { recursive: true })
  .filter((f) => f.endsWith(".js") && !f.endsWith(".test.js") && path.basename(f) !== "i18n.js")
  .map((f) => ({ file: f, text: fs.readFileSync(path.join(import.meta.dirname, f), "utf8") }));
const calls = sources.flatMap(({ file, text }) => [...text.matchAll(/(?<![\w.$])t\((?:"([^"]+)")?/g)].map((m) => ({ file, key: m[1] })));

test("every call of t names its key", () => {
  assert.ok(calls.length > 100, "calls not found");
  assert.deepEqual(calls.filter((c) => !c.key), []);
});

test("every key used is in the catalogue", () => {
  assert.deepEqual(calls.filter(({ key }) => !(key in DE) && !(`${key}.other` in DE)), []);
});

test("every key in the catalogue is used", () => {
  const used = new Set(calls.map((c) => c.key));
  assert.deepEqual(Object.keys(DE).filter((key) => !used.has(key) && !used.has(key.replace(/\.(one|other)$/, ""))), []);
});

test("every plural has all forms of its language", () => {
  const forms = new Intl.PluralRules("de").resolvedOptions().pluralCategories;
  const plurals = Object.keys(DE).filter((key) => key.endsWith(".other")).map((key) => key.slice(0, -".other".length));
  assert.ok(plurals.length > 0);
  assert.deepEqual(plurals.flatMap((key) => forms.map((form) => `${key}.${form}`)).filter((key) => !(key in DE)), []);
});

const translate = createTranslator("en", { hello: "Hello {name}", "event.one": "{count} event", "event.other": "{count} events" }, { ...DE });

test("t fills placeholders and keeps unknown ones", () => {
  assert.equal(translate("hello", { name: "$& {name}" }), "Hello $& {name}");
  assert.equal(translate("hello"), "Hello {name}");
});

test("t chooses the plural form by count", () => {
  assert.deepEqual([0, 1, 2].map((count) => translate("event", { count })), ["0 events", "1 event", "2 events"]);
});

test("t falls back to German, then to the key", () => {
  assert.equal(translate("common.close"), "Schließen");
  assert.equal(translate("near.hidden", { count: 1 }), "1 Termin ohne Ortsangabe ausgeblendet");
  assert.equal(translate("no.such.key"), "no.such.key");
});

test("pickLanguage uses <html lang> when there is a catalogue, else German", () => {
  assert.deepEqual(pickLanguage("de-AT"), { language: "de", locale: "de-AT" });
  for (const lang of [undefined, "", "en", "not a tag"]) assert.deepEqual(pickLanguage(lang), { language: "de", locale: "de" });
});
