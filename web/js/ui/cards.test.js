// Unit tests for ui/cards.js, the markup. Run with `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import "../german-page.test.js";
import { cardHtml, updateCardStatus } from "./cards.js";

const ev = { id: "a", title: "Konzert", date: "2026-12-23", startTime: "18:00", endTime: "20:00", ticketRequired: true };
const at = (hour) => new Date(2026, 11, 23, hour);

// As much of an element as updateCardStatus uses; counts the changes.
function fakeCard(className) {
  const badges = { innerHTML: "" };
  return {
    badges, writes: 0, value: className,
    get className() { return this.value; },
    set className(v) { this.value = v; this.writes++; },
    querySelector: () => badges
  };
}

test("the icon of an attribute has a role that may carry its name", () => {
  assert.match(String(cardHtml(ev, at(12), ev.date)), /<span role="img" title="Ticket nötig" aria-label="Ticket nötig">/);
});

test("cardHtml escapes what comes from a feed", () => {
  const text = `"><img src=x onerror=alert(1)>`;
  const hostile = { ...ev, id: text, title: text, category: text, startTime: text, endTime: text, location: { name: text } };
  const markup = String(cardHtml(hostile, at(12), ev.date));
  assert.doesNotMatch(markup, /<img/);
  assert.equal(markup.match(/&quot;&gt;&lt;img/g).length, 7);
});

test("updateCardStatus follows the time of the event", () => {
  const cases = [
    { hour: 19, className: "event-card event-card--running", badge: /Läuft/ },
    { hour: 21, className: "event-card event-card--ended", badge: /Beendet/ }
  ];
  for (const { hour, className, badge } of cases) {
    const card = fakeCard("event-card");
    updateCardStatus(card, ev, at(hour));
    assert.equal(card.className, className);
    assert.match(card.badges.innerHTML, badge);
  }
});

test("updateCardStatus leaves a card alone while its status stays", () => {
  const card = fakeCard("event-card event-card--running");
  updateCardStatus(card, ev, at(19));
  assert.equal(card.writes, 0);
  assert.equal(card.badges.innerHTML, "");
});
