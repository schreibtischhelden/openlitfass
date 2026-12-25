import assert from "node:assert/strict";
import { test } from "node:test";
import { isTranslated, translate } from "./translations.js";

const events = [
  { id: "lesung-1", title: "Lesung", description: "Aus dem Buch.", url: "https://musterstadt.test/lesung" },
  { id: "konzert-1", title: "Konzert", description: "Laut." }
];

test("translate replaces the texts that exist and names them", () => {
  // Act
  const [reading] = translate(events, { "lesung-1": { title: "Reading" } });

  // Assert
  assert.deepEqual(reading, { ...events[0], title: "Reading", translated: ["title"], original: events[0] });
  assert.equal(isTranslated(reading, "title"), true);
  assert.equal(isTranslated(reading, "description"), false);
  assert.equal(events[0].title, "Lesung");
});

test("translate leaves an item without texts as it is", () => {
  for (const texts of [undefined, {}, { "lesung-1": {} }, { "lesung-1": { title: "" } }]) {
    const items = translate(events, texts);

    assert.equal(items[0], events[0]);
    assert.equal(items[1], events[1]);
    assert.equal(isTranslated(items[0], "title"), false);
  }
});

test("translate does not take an id for a property every object has", () => {
  const [item] = translate([{ id: "constructor", title: "Titel" }], {});

  assert.deepEqual(item, { id: "constructor", title: "Titel" });
});
