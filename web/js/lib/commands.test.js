// Unit tests for commands.js, with the words of the catalogues. Run with
// `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { complete, completions, FILTER_KEYS, isCommand, parseCommand, SECTIONS } from "./commands.js";

const NAMES = [...SECTIONS, ...FILTER_KEYS, "free", "family", "ticket", "registration", "today", "tomorrow", "weekend", "week"];
const locales = path.join(import.meta.dirname, "..", "..", "locales");
const vocabulary = (lang) => {
  const texts = JSON.parse(fs.readFileSync(path.join(locales, `${lang}.json`), "utf8"));
  return { lang, words: Object.fromEntries(NAMES.map((name) => [name, texts[`backend.command.${name}`]])) };
};

const grammar = {
  vocabularies: [vocabulary("de"), vocabulary("en")],
  sections: SECTIONS,
  keys: FILTER_KEYS,
  radii: [1, 3, 5, 10],
  categories: ["Sport", "Kinder & Familie", "Märkte", "Spiel"],
  placeTypes: ["Park", "Kultur"],
  places: [{ id: "farm-1", name: "Knirpsenfarm" }, { id: "hall-1", name: "Rathaus" }, { id: "hall-2", name: "Rathaus" }]
};
const NONE = { radius: 0, categories: [], attributes: [], date: "", place: "" };
const read = (text) => parseCommand(text, grammar, { isComplete: true });
const typing = (text) => parseCommand(text, grammar);
const offered = (text) => completions(typing(text), grammar).map(({ word }) => word);

test("only a leading slash makes a command", () => {
  assert.deepEqual(["/", " /events", "events", "a/b", ""].map(isCommand), [true, true, false, false, false]);
});

test("every section is understood in both languages, whatever its case", () => {
  for (const text of ["/termine", "/events", "/EVENTS", "  /Events  ", "/ events"]) assert.equal(read(text).section, "events", text);
  const sections = ["/orte", "/places", "/gemerkt", "/saved", "/über", "/ueber", "/about", "/einstellungen", "/settings"].map((text) => read(text).section);
  assert.deepEqual(sections, ["places", "places", "saved", "saved", "about", "about", "about", "settings", "settings"]);
});

test("pairs become filters, in either language and mixed", () => {
  const wanted = { ...NONE, radius: 3, categories: ["Sport"] };
  for (const text of ["/events location:3km category:sport", "/termine ort:3km kategorie:sport", "/termine category:SPORT ort:3 KM", "/events  location : 3km   category: sport "]) {
    assert.deepEqual(read(text).filters, wanted, text);
    assert.equal(read(text).problem, null, text);
  }
  assert.deepEqual(read("/termine merkmal:kostenlos feature:family datum:woche").filters,
    { ...NONE, attributes: ["free", "family"], date: "week" });
  assert.equal(read("/events date:tomorrow").filters.date, "tomorrow");
  assert.equal(read("/termine datum:morgen").filters.date, "tomorrow");
  assert.deepEqual(read("/events period:week").problem, { kind: "key", word: "period" });
  assert.deepEqual(read("/events").filters, NONE);
});

test("a name with spaces is one word or in quotation marks", () => {
  for (const value of ["kinder-familie", '"Kinder & Familie"', "KinderFamilie"]) {
    assert.deepEqual(read(`/events category:${value} category:maerkte`).filters.categories, ["Kinder & Familie", "Märkte"], value);
  }
});

test("a category given twice counts once", () => {
  assert.deepEqual(read("/events category:sport kategorie:Sport").filters.categories, ["Sport"]);
});

test("the saved events take the filters of the events, without a place", () => {
  assert.deepEqual(read("/saved location:5km category:sport feature:free date:weekend").filters,
    { ...NONE, radius: 5, categories: ["Sport"], attributes: ["free"], date: "weekend" });
  assert.deepEqual(read("/saved place:knirpsenfarm").problem, { kind: "key", word: "place" });
});

test("places take a distance and one of their categories", () => {
  assert.deepEqual(read("/places location:3km category:park").filters, { ...NONE, radius: 3, categories: ["Park"] });
  assert.deepEqual(read("/orte kategorie:kultur").filters.categories, ["Kultur"]);
  assert.deepEqual(read("/places category:park category:kultur").problem, { kind: "repeated", word: "category" });
  assert.deepEqual(read("/places category:sport").problem, { kind: "value", word: "sport", key: "category" });
  assert.equal(read("/orte datum:morgen").filters.date, "tomorrow");
  assert.deepEqual(read("/places place:knirpsenfarm").problem, { kind: "key", word: "place" });
  assert.deepEqual(read("/places feature:free merkmal:familie").problem, null);
  assert.deepEqual(offered("/places "), ["location", "category", "feature", "date"]);
});

test("a place of the events is named by its name or its id", () => {
  assert.equal(read("/events place:farm-1").filters.place, "farm-1");
  assert.deepEqual(offered("/events place:2"), ["hall-2"]);
  assert.equal(read("/events place:knirpsenfarm").filters.place, "farm-1");
  assert.equal(read("/termine veranstaltungsort:Knirpsenfarm datum:heute").filters.place, "farm-1");
  assert.equal(read("/events place:hall-2").filters.place, "hall-2");
  assert.deepEqual(read("/events place:rathaus").problem, { kind: "value", word: "rathaus", key: "place" });
  assert.deepEqual(read("/events place:knirpsenfarm place:hall-1").problem, { kind: "repeated", word: "place" });
});

test("what does not fit is named", () => {
  const problems = {
    "/": { kind: "section", word: "/" },
    "/foo category:sport": { kind: "section", word: "/foo" },
    "/about category:sport": { kind: "noFilters", word: "/about" },
    "/events yoga": { kind: "key", word: "yoga" },
    "/events colour:red": { kind: "key", word: "colour" },
    "/events category:chess": { kind: "value", word: "chess", key: "category" },
    "/events location:4km": { kind: "value", word: "4km", key: "location" },
    "/events category:": { kind: "noValue", word: "category" },
    "/events category": { kind: "noValue", word: "category" },
    "/events location:1km ort:3km": { kind: "repeated", word: "ort" },
    "/events foo:1 bar:2": { kind: "key", word: "foo" }
  };
  for (const [text, problem] of Object.entries(problems)) assert.deepEqual(read(text).problem, problem, text);
});

test("the part being typed is a problem only when nothing starts like it", () => {
  for (const text of ["/", "/ev", "/termine", "/events ", "/events ca", "/events category:", "/events category:sp", "/events location:3"]) {
    assert.equal(typing(text).problem, null, text);
  }
  assert.deepEqual(typing("/evx").problem, { kind: "section", word: "/evx" });
  assert.deepEqual(typing("/events cx").problem, { kind: "key", word: "cx" });
  assert.deepEqual(typing("/events category:x").problem, { kind: "value", word: "x", key: "category" });
  assert.deepEqual(typing("/events foo:1 ca").problem, { kind: "key", word: "foo" });
});

test("sections are offered in both languages, that of the instance first", () => {
  assert.deepEqual(offered("/"), ["termine", "orte", "gemerkt", "über", "einstellungen", "events", "places", "saved", "about", "settings"]);
  assert.deepEqual(offered("/e"), ["einstellungen", "events"]);
  assert.equal(offered("/xyz").length, 10);
});

test("filters and values go on in the language of the section", () => {
  assert.deepEqual(offered("/termine "), ["ort", "kategorie", "merkmal", "datum", "veranstaltungsort"]);
  assert.deepEqual(offered("/events "), ["location", "category", "feature", "date", "place"]);
  assert.deepEqual(offered("/events kat"), ["kategorie"]);
  assert.deepEqual(offered("/events date:w"), ["weekend", "week"]);
  assert.deepEqual(offered("/termine merkmal:"), ["kostenlos", "familie", "ticket", "anmeldung"]);
  assert.deepEqual(offered("/events location:1"), ["1km", "10km"]);
});

test("what was given already is not offered again", () => {
  assert.deepEqual(offered("/events location:3km "), ["category", "feature", "date", "place"]);
  assert.deepEqual(offered("/events category:sport category:sp"), ["spiel"]);
  assert.deepEqual(offered("/events feature:free feature:"), ["family", "ticket", "registration"]);
});

test("a chosen word takes the place of the part being typed", () => {
  const completed = (text, word) => complete(typing(text), word);
  assert.equal(completed("/ev", "events"), "/events ");
  assert.equal(completed("/events", "location"), "/location "); // the section is still open
  assert.equal(completed("/events ", "location"), "/events location:");
  assert.equal(completed("/events location:3km cat", "category"), "/events location:3km category:");
  assert.equal(completed('/events category:"Kinder ', "kinder-familie"), "/events category:kinder-familie ");
});

test("an English instance has every word once", () => {
  const english = { ...grammar, vocabularies: [vocabulary("en")] };
  assert.equal(completions(parseCommand("/", english), english).length, SECTIONS.length);
  assert.equal(parseCommand("/termine", english, { isComplete: true }).problem?.kind, "section");
});

test("the words of the catalogues can be typed and are not ambiguous", () => {
  const kinds = [SECTIONS, FILTER_KEYS, ["free", "family", "ticket", "registration"], ["today", "weekend", "week"]];
  const all = fs.readdirSync(locales).map((file) => vocabulary(path.basename(file, ".json")));
  for (const { lang, words } of all) {
    for (const [name, word] of Object.entries(words)) assert.match(word ?? "", /^[\p{Ll}\d-]+$/u, `${lang}: ${name}`);
    for (const names of kinds) assert.equal(new Set(names.map((name) => words[name])).size, names.length, lang);
    // Nor may a word mean something else in English.
    for (const names of kinds) {
      for (const name of names) {
        const same = names.find((other) => grammar.vocabularies[1].words[other] === words[name]);
        assert.ok(same === undefined || same === name, `${lang}: ${words[name]}`);
      }
    }
  }
});
