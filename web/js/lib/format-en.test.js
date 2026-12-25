// Unit tests for lib/format.js in English. Run with `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import "../english-page.test.js";
import * as F from "./format.js";

const now = new Date(2026, 11, 23, 12);

test("dates are British, day before month", () => {
  assert.equal(F.dayHeading("2026-12-23", now), "Today · Wed 23 Dec");
  assert.equal(F.longDate("2026-12-24"), "Thursday, 24 December 2026");
  assert.equal(F.dateText("2027-03-01"), "01/03/2027");
  assert.equal(F.rangeText("zeitraum", { start: "2026-12-30", from: "2026-12-30", to: "2027-01-05" }), "30/12–05/01");
});

test("times use the 24-hour clock", () => {
  assert.equal(F.timeText({ startTime: "20:00", endTime: "22:00" }), "20:00 – 22:00");
  assert.equal(F.hoursText({ isOpen: false, change: { day: 0, minute: 545 } }, now), "Closed · opens today at 9:05");
  assert.equal(F.hoursText({ isOpen: true, change: { day: 2, minute: 600 } }, now), "Open now · until Friday 10:00");
  assert.equal(F.hoursTodayText({ state: "open", minute: 1080 }), "Open today until 18:00");
});

test("prices and distances use the decimal point", () => {
  assert.equal(F.priceText({ free: false, amount: 12 }), "€12");
  assert.equal(F.priceText({ free: false, advance: 11.34, door: 15 }), "Advance €11.34 · Door €15");
  assert.equal(F.distanceText(2.44), "2.4 km");
});
