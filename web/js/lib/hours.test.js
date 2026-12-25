// Unit tests for lib/hours.js. Run with `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import { hoursOn, hoursRuleOn, hoursStatus, hoursToday } from "./hours.js";

const h = (hour, minute = 0) => hour * 60 + minute;
const span = (start, end) => ({ start: h(start), end: h(end) });
// 2026-12-23 is a Wednesday (day 2, counted from Monday = 0).
const wed = (hour = 12, minute = 0) => new Date(2026, 11, 23, hour, minute);
const NONE = new Set();
const daily = [{ times: [span(10, 18)] }];

for (const [name, rule, date, isHoliday, want] of [
  ["a weekday that is listed", { days: [2] }, wed(), false, true],
  ["a weekday that is not listed", { days: [0, 1] }, wed(), false, false],
  ["no condition", {}, wed(), false, true],
  ["holidays only, on a normal day", { ph: true }, wed(), false, false],
  ["holidays only, on a holiday", { ph: true }, wed(), true, true],
  ["season: inside", { dates: [{ from: 401, to: 1031 }] }, new Date(2026, 5, 1), false, true],
  ["season: outside", { dates: [{ from: 401, to: 1031 }] }, wed(), false, false],
  ["season past the turn of the year", { dates: [{ from: 1101, to: 331 }] }, wed(), false, true],
  ["season of one year", { dates: [{ from: 1201, to: 1231, year: 2026 }] }, wed(), false, true],
  ["season of another year", { dates: [{ from: 1201, to: 1231, year: 2025 }] }, wed(), false, false],
  ["season of one year, ends in the next", { dates: [{ from: 1201, to: 131, year: 2025 }] }, new Date(2026, 0, 15), false, true]
]) {
  test(`hoursRuleOn: ${name}`, () => assert.equal(hoursRuleOn(rule, date, isHoliday), want));
}

test("hoursOn: the last matching rule wins, an additional one adds spans", () => {
  const base = { times: [span(10, 12)] };
  assert.deepEqual(hoursOn([base, { days: [2], times: [span(14, 16)] }], wed(), NONE).spans, [span(14, 16)]);
  assert.deepEqual(hoursOn([base, { days: [2], additional: true, times: [span(14, 16)] }], wed(), NONE).spans, [span(10, 12), span(14, 16)]);
  assert.deepEqual(hoursOn([base, { ph: true, off: true }], wed(), new Set(["2026-12-23"])), { spans: [], off: true, unknown: false });
});

test("hoursOn: a rule without times means all day, no rule means closed", () => {
  assert.deepEqual(hoursOn([{ days: [2] }], wed(), NONE).spans, [span(0, 24)]);
  assert.deepEqual(hoursOn([], wed(), NONE), { spans: [], off: true, unknown: false });
});

for (const [name, rules, now, want] of [
  ["open until the evening", daily, wed(12), { isOpen: true, change: { day: 0, minute: h(18) } }],
  ["closed at the closing minute, opens tomorrow", daily, wed(18), { isOpen: false, change: { day: 1, minute: h(10) } }],
  ["opens later today", daily, wed(8), { isOpen: false, change: { day: 0, minute: h(10) } }],
  ["open until midnight", [{ days: [2], times: [span(10, 24)] }], wed(12), { isOpen: true, change: { day: 0, minute: h(24) } }],
  ["open past midnight", [{ times: [span(20, 26)] }], wed(22), { isOpen: true, change: { day: 0, minute: h(2) } }],
  ["still open from yesterday", [{ times: [span(20, 26)] }], wed(1), { isOpen: true, change: { day: 0, minute: h(2) } }],
  ["open into the afternoon of the next day", [{ days: [2] }, { days: [3], times: [span(0, 14)] }], wed(12), { isOpen: true, change: { day: 1, minute: h(14) } }],
  ["always open", [{}], wed(12), { isOpen: true, change: null }],
  ["never open", [{ off: true }], wed(12), { isOpen: false, change: null }],
  ["unknown today", [{ unknown: true }], wed(12), null]
]) {
  test(`hoursStatus: ${name}`, () => assert.deepEqual(hoursStatus(rules, now, NONE), want));
}

test("hoursStatus leaves the rules unchanged", () => {
  const rules = [{ times: [span(10, 13), span(12, 18)] }];
  const before = structuredClone(rules);
  assert.equal(hoursStatus(rules, wed(12), NONE).change.minute, h(18));
  assert.deepEqual(rules, before);
});

const night = [{ times: [span(18, 26)] }];
for (const [name, rules, now, want] of [
  ["open", daily, wed(12), { state: "open", minute: h(18) }],
  ["not open yet", daily, wed(9), { state: "later", minute: h(10) }],
  ["closed again", daily, wed(18), { state: "over" }],
  ["a break at noon", [{ times: [span(10, 12), span(14, 18)] }], wed(13), { state: "later", minute: h(14) }],
  ["closed all day", [{ days: [3], times: [span(10, 18)] }], wed(12), { state: "closed" }],
  ["always closed", [], wed(12), { state: "closed" }],
  ["always open", [{}], wed(12), { state: "open" }],
  ["past midnight, in the evening", night, wed(20), { state: "open", minute: h(2) }],
  ["past midnight, after it", night, wed(1), { state: "open", minute: h(2) }],
  ["unknown today", [{ unknown: true }], wed(12), null]
]) {
  test(`hoursToday: ${name}`, () => assert.deepEqual(hoursToday(rules, now, NONE), want));
}

test("hoursToday: a holiday counts", () => {
  assert.deepEqual(hoursToday([...daily, { ph: true, off: true }], wed(12), new Set(["2026-12-23"])), { state: "closed" });
});
