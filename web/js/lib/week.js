/* openLitfass – the days of a period next to each other
   Pure functions without DOM: which days, how wide, which events of a day. */
import { addDays, iso, parseDate, timeState } from "./dates.js";

/** Longest period that stands in columns; a longer one is a list. */
export const MAX_COLUMNS = 7;
/** Events of a day in a week; the day itself shows the others. */
export const DAY_LIMIT = 10;

// Up to three days fit into the page. More need the width of the window.
const MAX_NARROW = 3;
// Width of a column in rem: seven of the smallest fit into 80rem.
const COLUMN_MIN = 10;
const COLUMN_MAX = 22;

/**
 * @param {string} from
 * @param {string} to
 * @returns {string[]} Every day from the first to the last one, both included.
 */
export function daysOf(from, to) {
  const days = [];
  for (let day = from; day <= to; day = iso(addDays(parseDate(day), 1))) days.push(day);
  return days;
}

/**
 * @param {number} days Days in columns.
 * @returns {boolean} Whether they are wider than the page and show a part of
 *   each day only.
 */
export function isWeek(days) { return days > MAX_NARROW; }

/**
 * @param {number} days Days in columns.
 * @param {{ page: number, content: number, gap: number, rem: number }} widths
 *   In px: room in the window, width of the content, gap between two columns,
 *   root font size.
 * @returns {{ columns: number, width: number }} Columns in a row, and the
 *   width of all of them. Fewer columns than days rather than too narrow ones.
 */
export function columnLayout(days, { page, content, gap, rem }) {
  const widest = days * COLUMN_MAX * rem + (days - 1) * gap;
  const width = isWeek(days) ? Math.max(content, Math.min(page, widest)) : content;
  const fitting = Math.floor((width + gap) / (COLUMN_MIN * rem + gap));
  return { columns: Math.max(1, Math.min(days, fitting)), width };
}

/**
 * The events of a day that a week shows: what has ended gives way first.
 *
 * @template {{ date: string, startTime?: string, endTime?: string }} T
 * @param {T[]} events Events of one day.
 * @param {Date} now
 * @param {number} [limit]
 * @returns {T[]} At most limit events, in the same order.
 */
export function excerpt(events, now, limit = DAY_LIMIT) {
  if (events.length <= limit) return events;
  const ended = events.filter((ev) => timeState(ev, now) === "ended");
  const left = new Set(ended.slice(0, events.length - limit));
  return events.filter((ev) => !left.has(ev)).slice(0, limit);
}
