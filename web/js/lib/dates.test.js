// Unit tests for lib/dates.js. Run with `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import * as D from "./dates.js";

// 2026-12-23 is a Wednesday.
const at = (time, day = "2026-12-23") => {
  const [h, m] = time.split(":").map(Number);
  const d = D.parseDate(day);
  d.setHours(h, m);
  return d;
};

test("iso and parseDate use local parts and are inverse", () => {
  assert.equal(D.iso(new Date(2026, 0, 5, 23, 59)), "2026-01-05");
  assert.equal(D.iso(D.parseDate("2026-03-29")), "2026-03-29");
});

test("addDays crosses months and years and keeps its argument", () => {
  const d = D.parseDate("2026-12-31");
  assert.equal(D.iso(D.addDays(d, 1)), "2027-01-01");
  assert.equal(D.iso(D.addDays(d, -31)), "2026-11-30");
  assert.equal(D.iso(d), "2026-12-31");
});

test("minutes reads a time and returns null for anything else", () => {
  assert.equal(D.minutes("20:15"), 1215);
  assert.equal(D.minutes("9:05"), 545);
  for (const none of [undefined, "", "abends"]) assert.equal(D.minutes(none), null);
});

test("zonedNow returns the wall clock of the zone", () => {
  const instant = new Date("2026-12-22T23:30:00Z");
  const berlin = D.zonedNow("Europe/Berlin", instant);
  assert.equal(D.iso(berlin), "2026-12-23");
  assert.equal(D.minutesOfDay(berlin), 30);
});

test("zonedNow falls back to the device time for an unknown zone", () => {
  const instant = new Date("2026-12-22T23:30:00Z");
  assert.equal(D.zonedNow("Nirgendwo/Hier", instant), instant);
});

const day = "2026-12-23";
for (const [name, ev, time, want] of [
  ["another day", { date: "2026-12-24", startTime: "10:00" }, "10:30", ""],
  ["all day", { date: day }, "03:00", "running"],
  ["before the start", { date: day, startTime: "20:00" }, "19:59", ""],
  ["at the start", { date: day, startTime: "20:00" }, "20:00", "running"],
  ["without an end: two hours", { date: day, startTime: "10:00" }, "11:59", "running"],
  ["without an end: over after two hours", { date: day, startTime: "10:00" }, "12:00", "ended"],
  ["an assumed duration: still running after two hours", { date: day, startTime: "10:00", assumedDuration: 180 }, "12:30", "running"],
  ["an assumed duration: over after it", { date: day, startTime: "10:00", assumedDuration: 45 }, "10:45", "ended"],
  ["at the end", { date: day, startTime: "10:00", endTime: "11:00" }, "11:00", "ended"],
  ["past midnight", { date: day, startTime: "22:00", endTime: "02:00" }, "23:59", "running"]
]) {
  test(`timeState: ${name}`, () => assert.equal(D.timeState(ev, at(time)), want));
}

test("shownEnd gives the estimated end only where the site shows it", () => {
  const event = { startTime: "23:00", assumedDuration: 120 };
  assert.equal(D.shownEnd(event), "");
  assert.equal(D.shownEnd({ ...event, showEstimatedEnd: true }), "01:00");
  assert.equal(D.shownEnd({ ...event, showEstimatedEnd: true, endTime: "23:30" }), "23:30");
});

test("longRunning holds the running events that outlast the next one", () => {
  const allDay = { id: "all", date: day };
  const fair = { id: "fair", date: day, startTime: "10:00", endTime: "20:00" };
  const off = { ...fair, id: "off", cancelled: true };
  const short = { id: "short", date: day, startTime: "10:00", endTime: "13:00" };
  const next = { id: "next", date: day, startTime: "14:00", endTime: "15:00" };
  const events = [allDay, fair, off, short, next];
  const ids = (time) => D.longRunning(events, at(time)).map((e) => e.id);

  assert.deepEqual(ids("12:00"), ["all", "fair"]);
  // An event leaves when it ends.
  assert.deepEqual(ids("20:00"), ["all"]);
  assert.deepEqual(ids("09:00"), ["all"]);
  assert.deepEqual(D.longRunning([fair], at("12:00")), []);
});

test("periodStart: a weekend starts on its Saturday, other periods on the day", () => {
  assert.equal(D.periodStart("weekend", "2026-12-23"), "2026-12-26");
  assert.equal(D.periodStart("weekend", "2026-12-26"), "2026-12-26");
  assert.equal(D.periodStart("weekend", "2026-12-27"), "2026-12-26");
  assert.equal(D.periodStart("day", "2026-12-27"), "2026-12-27");
  assert.equal(D.periodStart("period", "2026-12-27"), "2026-12-27");
});

test("isDay takes only days that exist", () => {
  assert.equal(D.isDay("2028-02-29"), true);
  for (const text of ["", "2027-02-29", "2027-13-01", "2027-6-1", "2027-06-01T10:00", "morgen"]) assert.equal(D.isDay(text), false, text);
});

for (const [name, period, anchor, today, want, days] of [
  ["today by default", "day", "", day, { start: day, from: day, to: day }],
  ["an old anchor counts as today", "day", "2026-01-01", day, { start: day, from: day, to: day }],
  ["seven days from the anchor", "period", "2026-12-30", day, { start: "2026-12-30", from: "2026-12-30", to: "2027-01-05" }],
  ["a free length", "period", "2027-06-11", day, { start: "2027-06-11", from: "2027-06-11", to: "2027-06-13" }, 3],
  ["a free period that has begun keeps its end", "period", "2026-12-22", day, { start: "2026-12-22", from: day, to: "2026-12-24" }, 3],
  ["a free period that is over counts as today", "period", "2026-12-20", day, { start: day, from: day, to: "2026-12-25" }, 3],
  ["a weekend that is over counts as the next one", "weekend", "2026-12-19", day, { start: "2026-12-26", from: "2026-12-26", to: "2026-12-27" }],
  ["on a Sunday the weekend shows from today", "weekend", "", "2026-12-27", { start: "2026-12-26", from: "2026-12-27", to: "2026-12-27" }]
]) {
  test(`periodRange: ${name}`, () => assert.deepEqual(D.periodRange(period, anchor, today, days), want));
}

test("stepDay moves by the length of the period", () => {
  const range = { start: "2026-12-26", from: "2026-12-27" };
  assert.equal(D.stepDay("day", { start: day, from: day }, 1), "2026-12-24");
  assert.equal(D.stepDay("weekend", range, 1), "2027-01-02");
  assert.equal(D.stepDay("weekend", range, -1), "2026-12-20");
  assert.equal(D.stepDay("period", { start: day, from: day }, 1), "2026-12-30");
  assert.equal(D.stepDay("period", { start: day, from: day }, 1, 10), "2027-01-02");
  assert.equal(D.stepDay("period", { start: day, from: day }, -1, 3), "2026-12-20");
});

test("dayCount counts both ends, also across the change of the clock", () => {
  assert.equal(D.dayCount("2026-12-23", "2026-12-23"), 1);
  assert.equal(D.dayCount("2026-12-30", "2027-01-05"), 7);
  assert.equal(D.dayCount("2027-03-27", "2027-03-29"), 3);
  assert.equal(D.dayCount("2026-10-24", "2026-10-26"), 3);
});

const shown = { from: "2026-12-25", to: "2026-12-31" };
for (const [name, field, value, want] of [
  ["a later first day keeps the last one", "from", "2026-12-28", { from: "2026-12-28", to: "2026-12-31" }],
  ["a first day after the last one takes it along", "from", "2027-02-01", { from: "2027-02-01", to: "2027-02-07" }],
  ["a first day before today counts as today", "from", "2026-01-01", { from: day, to: "2026-12-31" }],
  ["a later last day", "to", "2027-01-10", { from: "2026-12-25", to: "2027-01-10" }],
  ["a last day before the first one is corrected to it", "to", "2026-12-24", { from: "2026-12-25", to: "2026-12-25" }],
  ["at most 60 days", "to", "2027-06-01", { from: "2026-12-25", to: "2027-02-22" }]
]) {
  test(`editRange: ${name}`, () => assert.deepEqual(D.editRange(field, value, shown, day), want));
}

for (const [name, period, value, today, want] of [
  ["a day is the new date", "day", "2027-01-05", day, { from: "2027-01-05", to: "2027-01-05" }],
  ["a day before today is today", "day", "2026-01-01", day, { from: day, to: day }],
  ["a weekday gives the weekend that follows", "weekend", "2027-01-06", day, { from: "2027-01-09", to: "2027-01-10" }],
  ["a Sunday gives its weekend", "weekend", "2027-01-10", day, { from: "2027-01-09", to: "2027-01-10" }],
  ["on a Sunday the weekend shows from today", "weekend", "2026-01-01", "2026-12-27", { from: "2026-12-27", to: "2026-12-27" }]
]) {
  test(`editPeriod: ${name}`, () => assert.deepEqual(D.editPeriod(period, "to", value, shown, today), want));
}

test("editRange keeps at most 60 days when the first day moves back", () => {
  const range = { from: "2027-03-01", to: "2027-04-29" };
  assert.deepEqual(D.editRange("from", "2027-01-01", range, day), { from: "2027-01-01", to: "2027-03-01" });
});

test("a date name stands for days from today", () => {
  const friday = "2026-12-25";
  assert.deepEqual(D.namedRange("today", friday), { from: friday, to: friday });
  assert.deepEqual(D.namedRange("tomorrow", friday), { from: "2026-12-26", to: "2026-12-26" });
  assert.deepEqual(D.namedRange("weekend", friday), { from: "2026-12-26", to: "2026-12-27" });
  assert.deepEqual(D.namedRange("week", friday), { from: friday, to: "2026-12-31" });
  assert.deepEqual(D.namedPeriod("tomorrow", "2026-12-31"), { period: "day", day: "2027-01-01" });
});
