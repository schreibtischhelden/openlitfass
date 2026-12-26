// Unit tests for views/detail.js, the facts of an event. Run with
// `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import "../german-page.test.js";
import { state } from "../state.js";
import { factsHtml } from "./detail.js";

const ev = {
  id: "a", title: "Konzert", date: "2026-12-23", startTime: "18:00", endTime: "20:00",
  location: { name: "Musterhaus", address: "Musterstraße 1, 99999 Musterstadt" },
  price: { free: false, amount: 12 }, organizer: "Musterverein", familyFriendly: true
};
const facts = (changes) => String(factsHtml({ ...ev, ...changes }));
const labels = (markup) => [...markup.matchAll(/<\/svg>([^<]+)<\/dt>/g)].map((m) => m[1]);
const valueFor = (markup, label) => new RegExp(`</svg>${label}</dt><dd>(.*?)</dd>`).exec(markup)?.[1];

test("the facts are labelled and in a fixed order", () => {
  assert.deepEqual(labels(facts()), ["Wann", "Ort", "Preis", "Anmeldung", "Geeignet für", "Veranstalter"]);
});

test("an unknown fact has no line, the order stays", () => {
  const markup = facts({ price: { free: false, amount: null }, location: undefined, familyFriendly: false, organizer: "" });
  assert.deepEqual(labels(markup), ["Wann", "Anmeldung"]);
});

test("the registration line names registration and ticket", () => {
  const cases = [
    { ticketRequired: false, registrationRequired: false, want: "Nicht nötig" },
    { ticketRequired: false, registrationRequired: true, want: "Nötig" },
    { ticketRequired: true, registrationRequired: false, want: "Ticket nötig" },
    { ticketRequired: true, registrationRequired: true, want: "Nötig · Ticket nötig" }
  ];
  for (const { want, ...changes } of cases) assert.equal(valueFor(facts(changes), "Anmeldung"), want);
});

test("the name of the place links to its page and appears once", (t) => {
  state.placeById.set("haus", { id: "haus", name: "Musterhaus" });
  t.after(() => state.placeById.delete("haus"));

  const markup = facts({ placeId: "haus", organizer: "Musterhaus", location: { name: "Musterhaus", address: "Musterhaus, Musterstraße 1, 99999 Musterstadt" } });

  assert.equal(valueFor(markup, "Ort"), '<a href="../places/#haus">Musterhaus</a><span class="fact-line">Musterstraße 1, 99999 Musterstadt</span>');
  assert.equal(markup.match(/Musterhaus/g).length, 1);
});

test("a place without a page is plain text, without a link to a map or a route", () => {
  assert.equal(valueFor(facts(), "Ort"), 'Musterhaus<span class="fact-line">Musterstraße 1, 99999 Musterstadt</span>');
});

test("the facts escape what comes from a feed", () => {
  const text = "<img src=x>";
  assert.doesNotMatch(facts({ startTime: text, organizer: text, location: { name: text, address: text } }), /<img/);
});

test("on a page in another language place and organiser carry the language of the content", (t) => {
  const before = globalThis.document;
  globalThis.document = { ...before, documentElement: { lang: "en", dataset: { contentLang: "de" } } };
  t.after(() => { globalThis.document = before; });

  const markup = facts();

  assert.equal(valueFor(markup, "Ort"), '<span lang="de">Musterhaus</span><span class="fact-line" lang="de">Musterstraße 1, 99999 Musterstadt</span>');
  assert.equal(valueFor(markup, "Veranstalter"), '<span lang="de">Musterverein</span>');
});
