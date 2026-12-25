// Unit tests for i18n.js and the catalogues in ../locales/. The same checks
// for the keys of the back end are in backend/internal/i18n. Run with
// `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { BASE, createTranslator, fallbacks, formatLocale, loadLanguage, t } from "./i18n.js";

const web = path.join(import.meta.dirname, "..");
const read = (file) => fs.readFileSync(path.join(web, file), "utf8");
const catalogues = Object.fromEntries(fs.readdirSync(path.join(web, "locales"))
  .map((file) => [path.basename(file, ".json"), JSON.parse(read(`locales/${file}`))]));
const base = catalogues[BASE];

const callsIn = (file) => [...read(file).matchAll(/(?<![\w.$])t\((?:"([^"]+)")?/g)].map((m) => ({ file, key: m[1] }));
const calls = fs.readdirSync(import.meta.dirname, { recursive: true })
  .map((f) => `js/${f.replaceAll("\\", "/")}`)
  .filter((f) => f.endsWith(".js") && !f.endsWith(".test.js") && f !== "js/i18n.js")
  .flatMap(callsIn);
const exists = (key) => key in base || `${key}.other` in base;
const withoutForm = (key) => key.replace(/\.(zero|one|two|few|many|other)$/, "");

test("every call of t names its key", () => {
  assert.ok(calls.length > 100, "calls not found");
  assert.deepEqual(calls.filter((c) => !c.key), []);
});

test("every key used is in the catalogue and in the page", () => {
  assert.deepEqual(calls.filter(({ key }) => !exists(key) || key.startsWith("backend.")), []);
});

test("every key in the catalogue is used", () => {
  const pages = ["index.html", ...fs.readdirSync(path.join(web, "templates")).map((file) => `templates/${file}`)];
  const inPages = pages.flatMap((file) => [...read(file).matchAll(/\{\{[tn] "([^"]+)"/g)].map((m) => m[1]));
  const used = new Set([...calls.map((c) => c.key), ...inPages]);
  const front = Object.keys(base).filter((key) => !key.startsWith("backend."));
  assert.deepEqual(front.filter((key) => !used.has(key) && !used.has(withoutForm(key))), []);
});

test("the static pages carry every text their scripts use", () => {
  // Arrange: the areas in the template, the modules it loads for them.
  // Without bundles (build-site -bundle=false): the modules that a bundle holds.
  const layout = read("templates/layout.html").replace(/\{\{if \.Bundled\}\}[\s\S]*?\{\{else\}\}/g, "");
  const areas = [.../\{\{texts ([^}]+)\}\}/.exec(layout)[1].matchAll(/"([^"]+)"/g)].map((m) => m[1]);
  const modules = [...layout.matchAll(/(?:href|src)="\{\{\.Assets\}\}(js\/[^"]+\.js)"/g)].map((m) => m[1]);

  // Act
  const keys = modules.filter((file) => file !== "js/i18n.js").flatMap(callsIn).map((c) => c.key);

  // Assert
  assert.ok(keys.length > 5, "calls not found");
  assert.deepEqual(keys.filter((key) => !areas.some((area) => key.startsWith(area))), []);
  assert.deepEqual(areas.filter((area) => !keys.some((key) => key.startsWith(area))), []);
});

for (const [language, texts] of Object.entries(catalogues)) {
  const plurals = [...new Set(Object.keys(texts).filter((key) => key.endsWith(".other")).map(withoutForm))];
  const placeholders = (text) => [...new Set(text.match(/\{\w+\}/g))].sort();

  test(`${language}: every plural has all forms of its language`, () => {
    const forms = new Intl.PluralRules(language).resolvedOptions().pluralCategories;
    assert.deepEqual(plurals.flatMap((key) => forms.map((form) => `${key}.${form}`)).filter((key) => !(key in texts)), []);
  });

  test(`${language}: every text has the placeholders of the base language`, () => {
    assert.deepEqual(Object.keys(texts).filter((key) => !(key in base)), []);
    assert.deepEqual(Object.keys(texts).filter((key) => String(placeholders(texts[key])) !== String(placeholders(base[key]))), []);
  });

  // A variant (en-x-pirate) may leave texts to its language.
  if (!language.includes("-")) {
    test(`${language}: no text is missing`, () => {
      assert.deepEqual(Object.keys(base).filter((key) => !(key in texts)), []);
    });
  }
}

const translate = createTranslator("en", { hello: "Hello {name}", "event.one": "{count} event", "event.other": "{count} events" });

test("t fills placeholders and keeps unknown ones", () => {
  assert.equal(translate("hello", { name: "$& {name}" }), "Hello $& {name}");
  assert.equal(translate("hello"), "Hello {name}");
});

test("t chooses the plural form by count", () => {
  assert.deepEqual([0, 1, 2].map((count) => translate("event", { count })), ["0 events", "1 event", "2 events"]);
});

test("t gives the key when there is no text", () => {
  assert.equal(translate("no.such.key"), "no.such.key");
  assert.equal(t("common.close"), "common.close"); // no page here
});

test("fallbacks go from the variant to its language to the base language", () => {
  assert.deepEqual(fallbacks("en-x-pirate"), ["en-x-pirate", "en"]);
  assert.deepEqual(fallbacks("de-Latn-AT"), ["de-latn-at", "de-latn", "de", BASE]);
  assert.deepEqual(fallbacks(BASE), [BASE]);
  assert.deepEqual(fallbacks("den"), ["den", BASE]);
});

// Loads from these files; anything else does not exist.
const files = { fr: { hello: "Salut", bye: "Au revoir" }, "fr-x-pirate": { hello: "Ohé" }, [BASE]: { hello: "Hallo", bye: "Tschüss", only: "Nur hier" } };
const load = async (tag) => files[tag] ?? null;

test("loadLanguage fills missing texts along the chain", async () => {
  const { locale, t: translated } = await loadLanguage("fr-x-pirate", load);
  assert.equal(locale, "fr-x-pirate");
  assert.deepEqual(["hello", "bye", "only"].map((key) => translated(key)), ["Ohé", "Au revoir", "Nur hier"]);
});

test("loadLanguage stays with the base language as a whole without any texts", async () => {
  const { locale, t: translated } = await loadLanguage("den", load);
  assert.equal(locale, BASE);
  assert.equal(translated("hello"), "Hallo");
});

test("loadLanguage fails when a file cannot be loaded", async () => {
  await assert.rejects(loadLanguage("fr", async () => { throw new TypeError("offline"); }), /offline/);
});

test("formatLocale reads any English as British", () => {
  assert.deepEqual(["en", "en-US", "en-x-pirate", "de-AT"].map(formatLocale), ["en-GB", "en-GB", "en-GB", "de-AT"]);
});
