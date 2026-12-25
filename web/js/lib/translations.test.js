import assert from "node:assert/strict";
import { test } from "node:test";
import { languageOf, translate } from "./translations.js";

const events = [
  { id: "lesung-1", title: "Lesung", description: "Aus dem Buch.", url: "https://musterstadt.test/lesung" },
  { id: "konzert-1", title: "Konzert", description: "Laut." }
];

test("translate replaces the texts that exist and names them", () => {
  // Act
  const [reading] = translate(events, { "lesung-1": { title: "Reading" } });

  // Assert
  assert.deepEqual(reading, { ...events[0], title: "Reading", translated: ["title"], original: events[0] });
  assert.equal(languageOf(reading, "title"), "");
  assert.equal(languageOf(reading, "description"), undefined);
  assert.equal(events[0].title, "Lesung");
});

test("translate leaves an item without texts as it is", () => {
  for (const texts of [undefined, {}, { "lesung-1": {} }, { "lesung-1": { title: "" } }]) {
    const items = translate(events, texts);

    assert.equal(items[0], events[0]);
    assert.equal(items[1], events[1]);
    assert.equal(languageOf(items[0], "title"), undefined);
  }
});

test("translate does not take an id for a property every object has", () => {
  const [item] = translate([{ id: "constructor", title: "Titel" }], {});

  assert.deepEqual(item, { id: "constructor", title: "Titel" });
});

test("languageOf names the language of the item, and that of a description from elsewhere", () => {
  const item = { language: "de", descriptionLanguage: "en" };

  assert.equal(languageOf(item), "de");
  assert.equal(languageOf(item, "title"), "de");
  assert.equal(languageOf(item, "description"), "en");
  assert.equal(languageOf({ language: "de" }, "description"), "de");
});
