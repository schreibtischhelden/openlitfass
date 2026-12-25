import test from "node:test";
import assert from "node:assert/strict";
import { columnLayout, daysOf, excerpt, isWeek } from "./week.js";

test("daysOf lists every day, also across months and the change of the clock", () => {
  assert.deepEqual(daysOf("2026-10-24", "2026-10-26"), ["2026-10-24", "2026-10-25", "2026-10-26"]);
  assert.deepEqual(daysOf("2026-12-31", "2027-01-01"), ["2026-12-31", "2027-01-01"]);
  assert.deepEqual(daysOf("2026-12-24", "2026-12-24"), ["2026-12-24"]);
});

const widths = (window, content = 1120) => ({ page: window - 32, content, gap: 12, rem: 16 });

test("seven days stand side by side from 80rem on, also next to a scroll bar", () => {
  assert.deepEqual(columnLayout(7, widths(1280 - 17)), { columns: 7, width: 1231 });
  assert.deepEqual(columnLayout(7, widths(1920)), { columns: 7, width: 1888 });
});

test("columns do not grow without end", () => {
  assert.deepEqual(columnLayout(7, widths(3840)), { columns: 7, width: 7 * 352 + 6 * 12 });
  assert.equal(columnLayout(4, widths(3840)).width, 4 * 352 + 3 * 12);
});

test("up to three days stay as wide as the content", () => {
  assert.equal(isWeek(3), false);
  assert.equal(isWeek(4), true);
  assert.deepEqual(columnLayout(2, widths(1920)), { columns: 2, width: 1120 });
});

test("without room there are fewer columns, never none", () => {
  assert.deepEqual(columnLayout(7, { ...widths(1280), rem: 24 }), { columns: 5, width: 1248 });
  assert.equal(columnLayout(2, { page: 0, content: 0, gap: 12, rem: 16 }).columns, 1);
});

const event = (startTime) => ({ date: "2026-12-24", startTime, endTime: `${startTime.slice(0, 2)}:30` });
const events = ["08:00", "09:00", "10:00", "11:00", "12:00"].map(event);
const times = (shown) => shown.map((ev) => ev.startTime);
const at = (hour) => new Date(2026, 11, 24, hour, 45);

test("excerpt keeps a day within the limit", () => {
  assert.equal(excerpt(events, at(23), 5), events);
  assert.deepEqual(times(excerpt(events, at(7), 3)), ["08:00", "09:00", "10:00"]);
});

test("excerpt leaves out ended events first, the earliest before the later ones", () => {
  assert.deepEqual(times(excerpt(events, at(9), 3)), ["10:00", "11:00", "12:00"]);
  assert.deepEqual(times(excerpt(events, at(10), 3)), ["10:00", "11:00", "12:00"]);
  assert.deepEqual(times(excerpt(events, at(23), 3)), ["10:00", "11:00", "12:00"]);
});
