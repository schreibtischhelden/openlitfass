/* openLitfass – opening hours of a place (places.json "hours")
   The back end delivers the parsed rules (hoursRules, same meaning as in
   places/hours.go) and the weekly overview. This only works out "open now".
   Pure functions without DOM and without text. */
import { addDays, iso, minutesOfDay, parseDate } from "./dates.js";

const DAY = 24 * 60;

/** @typedef {{ start: number, end: number }} Span Minutes since midnight; end > 1440: past midnight. */

/**
 * @param {DateRange} range
 * @param {Date} d
 */
function inDateRange(range, d) {
  const md = (d.getMonth() + 1) * 100 + d.getDate();
  const y = d.getFullYear();
  const wraps = range.from > range.to; // past the turn of the year
  if (!range.year) {
    return wraps ? md >= range.from || md <= range.to : md >= range.from && md <= range.to;
  }
  if (wraps) return (y === range.year && md >= range.from) || (y === range.year + 1 && md <= range.to);
  return y === range.year && md >= range.from && md <= range.to;
}

/**
 * Does a rule apply on a day?
 *
 * @param {{ dates?: { from: number, to: number, year?: number }[], days?: number[], ph?: boolean }} rule
 *   Dates as month * 100 + day, days from 0 = Monday, ph = public holidays.
 * @param {Date} d
 * @param {boolean} isHoliday
 * @returns {boolean}
 */
export function hoursRuleOn(rule, d, isHoliday) {
  if (rule.dates?.length && !rule.dates.some((range) => inDateRange(range, d))) return false;
  if (rule.ph && isHoliday) return true;
  if (rule.days?.length) return rule.days.includes((d.getDay() + 6) % 7);
  return !rule.ph;
}

/**
 * Opening spans of one day. The last matching rule wins; an "additional" one
 * adds to it.
 *
 * @param {HoursRule[]} rules
 * @param {Date} d
 * @param {Set<string>} holidays Days as YYYY-MM-DD.
 * @returns {{ spans: Span[], off: boolean, unknown: boolean }}
 */
export function hoursOn(rules, d, holidays) {
  const isHoliday = holidays.has(iso(d));
  let result = /** @type {{ spans: Span[], off: boolean, unknown: boolean } | null} */ (null);
  for (const r of rules) {
    if (!hoursRuleOn(r, d, isHoliday)) continue;
    const isClosed = Boolean(r.off || r.unknown);
    const spans = isClosed ? [] : r.times?.length ? r.times : [{ start: 0, end: DAY }];
    if (r.additional && result && !result.off && !result.unknown) {
      result.spans = result.spans.concat(spans);
      continue;
    }
    result = { spans, off: Boolean(r.off), unknown: Boolean(r.unknown) };
  }
  return result || { spans: [], off: true, unknown: false };
}

/**
 * @param {HoursRule[]} rules
 * @param {{ from: string, to: string }} range Days as YYYY-MM-DD.
 * @param {Set<string>} holidays
 * @returns {boolean} Open at some time on one of the days; hours that are
 *   unknown do not count.
 */
export function isOpenDuring(rules, { from, to }, holidays) {
  for (let day = parseDate(from); iso(day) <= to; day = addDays(day, 1)) {
    if (hoursOn(rules, day, holidays).spans.length) return true;
  }
  return false;
}

/** @param {Span[]} spans */
function mergeSpans(spans) {
  const merged = /** @type {Span[]} */ ([]);
  for (const span of [...spans].sort((a, b) => a.start - b.start)) {
    const last = merged.at(-1);
    if (last && span.start <= last.end) last.end = Math.max(last.end, span.end);
    else merged.push({ ...span });
  }
  return merged;
}

/**
 * Status for now.
 *
 * @param {HoursRule[]} rules
 * @param {Date} now
 * @param {Set<string>} holidays
 * @returns {{ isOpen: boolean, change: { day: number, minute: number } | null } | null}
 *   change is the next closing or opening time, day counted from today
 *   (0, 1440 = midnight at the end of today); null when there is none within
 *   a week. null as a whole when the hours of today are unknown.
 */
export function hoursStatus(rules, now, holidays) {
  const base = new Date(now.getFullYear(), now.getMonth(), now.getDate());
  const current = minutesOfDay(now);
  const spans = [];
  for (let n = -1; n <= 7; n++) {
    const day = hoursOn(rules, addDays(base, n), holidays);
    if (n === 0 && day.unknown) return null;
    for (const s of day.spans) spans.push({ start: s.start + n * DAY, end: s.end + n * DAY });
  }
  const merged = mergeSpans(spans);
  const open = merged.find((s) => s.start <= current && current < s.end);
  if (open) return { isOpen: true, change: open.end > 7 * DAY ? null : closingTime(open.end) };
  const next = merged.find((s) => s.start > current && s.start < 8 * DAY);
  return { isOpen: false, change: next ? { day: Math.floor(next.start / DAY), minute: next.start % DAY } : null };
}

// Until noon of the next day a closing time belongs to the night of today.
/** @param {number} end */
function closingTime(end) {
  if (end <= DAY) return { day: 0, minute: end };
  if (end < DAY + 12 * 60) return { day: 0, minute: end - DAY };
  return { day: Math.floor(end / DAY), minute: end % DAY };
}

/**
 * What the hours mean for the rest of today, for the list of places.
 *
 * @param {HoursRule[]} rules
 * @param {Date} now
 * @param {Set<string>} holidays
 * @returns {{ state: "open" | "later" | "over" | "closed", minute?: number } | null}
 *   open: until minute, without it all day; later: opens at minute; over: was
 *   open today; null when the hours of today are unknown.
 */
export function hoursToday(rules, now, holidays) {
  const status = hoursStatus(rules, now, holidays);
  if (!status) return null;
  const { isOpen, change } = status;
  if (change?.day === 0) return { state: isOpen ? "open" : "later", minute: change.minute };
  if (isOpen) return { state: "open" };
  return { state: hoursOn(rules, now, holidays).spans.length ? "over" : "closed" };
}
