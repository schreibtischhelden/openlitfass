// Unit tests for lib/format.js in German. Run with `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import "../german-page.test.js";
import * as F from "./format.js";

const now = new Date(2026, 11, 23, 12);

test("dayHeading names today and tomorrow", () => {
  assert.equal(F.dayHeading("2026-12-23", now), "Heute · Mi 23. Dez");
  assert.equal(F.dayHeading("2026-12-24", now), "Morgen · Do 24. Dez");
  assert.equal(F.dayHeading("2026-12-25", now), "Fr 25. Dez");
});

test("weekdays and months keep their German names in every form", () => {
  const months = ["Jan", "Feb", "Mär", "Apr", "Mai", "Jun", "Jul", "Aug", "Sep", "Okt", "Nov", "Dez"];
  const days = ["So", "Mo", "Di", "Mi", "Do", "Fr", "Sa"];
  months.forEach((month, i) => {
    const day = `2027-${String(i + 1).padStart(2, "0")}-05`;
    assert.equal(F.dayHeading(day, now), `${days[new Date(2027, i, 5).getDay()]} 5. ${month}`);
  });
});

test("longDate and dateText write the date out", () => {
  assert.equal(F.longDate("2026-12-03"), "Donnerstag, 3. Dezember 2026");
  assert.equal(F.longDate("2027-03-01"), "Montag, 1. März 2027");
  assert.equal(F.dateText("2027-03-01"), "01.03.2027");
});

test("rangeText shows a day with its weekday, a period with both ends", () => {
  assert.equal(F.rangeText("tag", { start: "2027-01-02", from: "2027-01-02", to: "2027-01-02" }), "Sa, 02.01.");
  assert.equal(F.rangeText("zeitraum", { start: "2026-12-30", from: "2026-12-30", to: "2027-01-05" }), "30.12.–05.01.");
  assert.equal(F.rangeText("wochenende", { start: "2026-12-26", from: "2026-12-27", to: "2026-12-27" }), "27.12.");
});

test("timeText shows start and end when known", () => {
  assert.equal(F.timeText({}), "ganztägig");
  assert.equal(F.timeText({ startTime: "20:00" }), "20:00 Uhr");
  assert.equal(F.timeText({ startTime: "20:00", endTime: "22:00" }), "20:00 – 22:00 Uhr");
});

test("relativeTime counts minutes and hours, then gives the day", () => {
  const ago = (mins) => F.relativeTime(new Date(now.getTime() - mins * 60_000), now.getTime());
  assert.deepEqual([0, 59, 60, 47 * 60, 48 * 60].map(ago), ["vor 1 Min.", "vor 59 Min.", "vor 1 Std.", "vor 47 Std.", "am 21. Dez"]);
});

for (const [status, want] of [
  [{ isOpen: true, change: null }, "Jetzt geöffnet"],
  [{ isOpen: true, change: { day: 0, minute: 1080 } }, "Jetzt geöffnet · bis 18:00 Uhr"],
  [{ isOpen: true, change: { day: 1, minute: 840 } }, "Jetzt geöffnet · bis morgen 14:00 Uhr"],
  [{ isOpen: false, change: null }, "Geschlossen"],
  [{ isOpen: false, change: { day: 0, minute: 545 } }, "Geschlossen · öffnet heute um 9:05 Uhr"],
  [{ isOpen: false, change: { day: 2, minute: 600 } }, "Geschlossen · öffnet Freitag um 10:00 Uhr"]
]) {
  test(`hoursText: ${want}`, () => assert.equal(F.hoursText(status, now), want));
}

for (const [today, want] of [
  [{ state: "open", minute: 1080 }, "Heute geöffnet bis 18:00 Uhr"],
  [{ state: "open" }, "Heute geöffnet"],
  [{ state: "later", minute: 545 }, "Heute geöffnet ab 9:05 Uhr"],
  [{ state: "over" }, "Heute nicht mehr geöffnet"],
  [{ state: "closed" }, "Heute geschlossen"],
  [null, ""]
]) {
  test(`hoursTodayText: "${want}"`, () => assert.equal(F.hoursTodayText(today), want));
}

// Intl separates amount and € with a no-break space.
const nbsp = (s) => s.replaceAll(" €", "\u00a0€");
for (const [name, price, want] of [
  ["unknown", undefined, ""],
  ["known not to be free", { free: false, amount: null }, ""],
  ["free", { free: true, amount: null }, "Kostenlos"],
  ["whole euros", { free: false, amount: 12 }, "12 €"],
  ["cents, always two decimals", { free: false, amount: 12.5 }, "12,50 €"],
  ["advance sale", { free: false, advance: 11.34 }, "VVK 11,34 €"],
  ["door", { free: false, door: 15 }, "AK 15 €"],
  ["both", { free: false, amount: null, advance: 13.5, door: 15 }, "VVK 13,50 € · AK 15 €"],
  ["a kind wins over the amount", { free: false, amount: 9, advance: 11 }, "VVK 11 €"],
  ["values that are not numbers", { free: false, amount: "12", advance: null, door: NaN }, ""]
]) {
  test(`priceText: ${name}`, () => assert.equal(F.priceText(price), nbsp(want)));
}

test("distanceText rounds for display", () => {
  for (const [km, want] of [
    [0, "< 100 m"], [0.05, "< 100 m"], [0.1, "100 m"], [0.37, "350 m"], [0.96, "950 m"],
    [0.98, "1,0 km"], [1, "1,0 km"], [2.44, "2,4 km"], [9.94, "9,9 km"], [9.96, "10 km"],
    [12.4, "12 km"], [123.6, "124 km"], [1234, "1234 km"]
  ]) {
    assert.equal(F.distanceText(km), want, `distanceText(${km})`);
  }
  for (const none of [-1, NaN, Infinity, null]) assert.equal(F.distanceText(none), "");
});

test("sizeText switches to KB at 1024 bytes", () => {
  assert.deepEqual([0, 1023, 1024, 1536].map(F.sizeText), ["0 Byte", "1023 Byte", "1,0 KB", "1,5 KB"]);
});

test("addressWithoutName drops the repeated name only", () => {
  const cases = [
    ["Musterstraße 1, 99999 Musterstadt", "Musterhaus", "Musterstraße 1, 99999 Musterstadt"],
    ["Musterhaus, Café, Musterstraße 1", "musterhaus ", "Café, Musterstraße 1"],
    ["Musterhausweg 1", "Musterhaus", "Musterhausweg 1"],
    ["Musterhaus", "Musterhaus", ""],
    [" Musterstraße 1", "", "Musterstraße 1"]
  ];
  for (const [address, name, want] of cases) assert.equal(F.addressWithoutName(address, name), want);
});
