/* openLitfass – dates, periods and the time status of events
   Pure functions without DOM and without text. Days are strings
   (YYYY-MM-DD), which compare correctly as they are. */

/**
 * @typedef {"day" | "weekend" | "period"} Period A day, a weekend, or a number of
 *   days from a chosen one.
 */

/** @typedef {"today" | "tomorrow" | "weekend" | "week"} DateName A day or days named by a search command. */

/** Length of a free period unless another one is chosen. */
export const DEFAULT_DAYS = 7;
/** Longest free period; as far as the embed page reaches, see embed.go. */
export const MAX_DAYS = 60;

const DAY_MINUTES = 24 * 60;
// How long an event without an end time counts as running, in minutes.
const DEFAULT_DURATION = 120;

/**
 * Local date parts instead of toISOString(), which converts to UTC and jumps
 * to the wrong day around midnight.
 *
 * @param {Date} d
 * @returns {string} YYYY-MM-DD
 */
export function iso(d) {
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

/**
 * @param {string} s YYYY-MM-DD
 * @returns {Date} Local midnight of that day.
 */
export function parseDate(s) {
  const [y, m, d] = s.split("-").map(Number);
  return new Date(y, m - 1, d);
}

/**
 * @param {Date} d
 * @param {number} n Days, may be negative.
 * @returns {Date} A new date.
 */
export function addDays(d, n) {
  const r = new Date(d);
  r.setDate(r.getDate() + n);
  return r;
}

/**
 * @param {string | undefined} hm "20:15"
 * @returns {number | null} Minutes since midnight.
 */
export function minutes(hm) {
  const m = /^(\d{1,2}):(\d{2})/.exec(hm || "");
  return m ? Number(m[1]) * 60 + Number(m[2]) : null;
}

/**
 * @param {Date} d
 * @returns {number} Minutes since midnight.
 */
export function minutesOfDay(d) {
  return d.getHours() * 60 + d.getMinutes();
}

const zoneFormats = new Map();
/** @param {string} timeZone */
function zoneFormat(timeZone) {
  if (!zoneFormats.has(timeZone)) {
    let format = null;
    try {
      format = new Intl.DateTimeFormat("en-GB", { timeZone, hourCycle: "h23",
        year: "numeric", month: "numeric", day: "numeric", hour: "numeric", minute: "numeric", second: "numeric" });
    } catch { /* unknown time zone: device time */ }
    zoneFormats.set(timeZone, format);
  }
  return zoneFormats.get(timeZone);
}

/**
 * Wall-clock time in a time zone. The events are in the time zone of the
 * instance, not of the device, and browsers with fingerprinting protection
 * (Firefox resistFingerprinting, LibreWolf, Tor) report UTC: there "today"
 * would still be yesterday until 1 am.
 *
 * @param {string} timeZone
 * @param {Date} [now]
 * @returns {Date} A date whose local parts (getDate, getHours …) are the time
 *   in the zone; the device time for an unknown zone.
 */
export function zonedNow(timeZone, now = new Date()) {
  const format = zoneFormat(timeZone);
  if (!format) return now;
  const p = /** @type {Record<string, number>} */ ({});
  for (const part of format.formatToParts(now)) p[part.type] = Number(part.value);
  return new Date(p.year, p.month - 1, p.day, p.hour, p.minute, p.second);
}

/**
 * The end time to show: that of the source, else, where the site is set to,
 * the start plus the assumed duration.
 *
 * @param {{ startTime?: string, endTime?: string, assumedDuration?: number, showEstimatedEnd?: boolean }} ev
 * @returns {string} HH:MM, "" for none.
 */
export function shownEnd(ev) {
  const start = minutes(ev.startTime);
  if (ev.endTime || !ev.showEstimatedEnd || !ev.assumedDuration || start === null) return ev.endTime || "";
  const end = (start + ev.assumedDuration) % DAY_MINUTES;
  return `${String(Math.floor(end / 60)).padStart(2, "0")}:${String(end % 60).padStart(2, "0")}`;
}

// End of an event in minutes; an end before the start means "past midnight"
// and counts until the end of the day, as does an all-day event.
/** @param {{ startTime?: string, endTime?: string, assumedDuration?: number }} ev */
function endMinutes(ev) {
  const start = minutes(ev.startTime);
  const end = minutes(ev.endTime);
  if (start === null) return DAY_MINUTES;
  if (end === null) return start + (ev.assumedDuration || DEFAULT_DURATION);
  return end <= start ? DAY_MINUTES : end;
}

/**
 * Time status of an event.
 *
 * @param {{ date: string, startTime?: string, endTime?: string, assumedDuration?: number }} ev
 * @param {Date} now
 * @returns {"running" | "ended" | ""} "" for later today or another day.
 */
export function timeState(ev, now) {
  if (ev.date !== iso(now)) return "";
  const start = minutes(ev.startTime);
  if (start === null) return "running";
  const current = minutesOfDay(now);
  if (current >= endMinutes(ev)) return "ended";
  return current >= start ? "running" : "";
}

/**
 * Long events (#42): running now and ending later than the next event that
 * starts after them. The list opens at what starts next, so they would be
 * above the screen although they still run; the strip under the date bar holds
 * them. Cancelled events do not run.
 *
 * @param {CalendarEvent[]} events Events of today.
 * @param {Date} now
 * @returns {CalendarEvent[]}
 */
export function longRunning(events, now) {
  const startOf = (/** @type {CalendarEvent} */ ev) => minutes(ev.startTime) ?? -1;
  const held = events.filter((ev) => !ev.cancelled);
  return held.filter((ev) => {
    if (timeState(ev, now) !== "running") return false;
    const next = held.filter((n) => startOf(n) > startOf(ev))
      .reduce((a, n) => (!a || startOf(n) < startOf(a) ? n : a), /** @type {CalendarEvent | null} */ (null));
    return next !== null && endMinutes(ev) > endMinutes(next);
  });
}

/**
 * @param {string} s
 * @returns {boolean} Whether it is a day that exists, as YYYY-MM-DD.
 */
export function isDay(s) { return /^\d{4}-\d{2}-\d{2}$/.test(s) && iso(parseDate(s)) === s; }

/**
 * First day of the period around a day: the day itself, for a weekend its
 * Saturday (on a Sunday the one before).
 *
 * @param {Period} period
 * @param {string} day
 * @returns {string}
 */
export function periodStart(period, day) {
  if (period !== "weekend") return day;
  const d = parseDate(day);
  const weekday = d.getDay(); // 0 = Sunday
  return iso(addDays(d, weekday === 0 ? -1 : 6 - weekday));
}

/**
 * @param {Period} period
 * @param {number} days
 */
function periodLength(period, days) {
  return period === "period" ? days : period === "weekend" ? 2 : 1;
}

/**
 * The chosen period. One that has begun keeps its end, so that a link to a
 * festival shows the days that are left; one that is over, from an old link or
 * from before midnight, counts as the one of today.
 *
 * @param {Period} period
 * @param {string} anchor A day in the period; "" = today.
 * @param {string} today
 * @param {number} [days] Length of a free period.
 * @returns {{ start: string, from: string, to: string }} start is the first
 *   day of the period, from the first one shown (never before today).
 */
export function periodRange(period, anchor, today, days = DEFAULT_DAYS) {
  const lastDay = (/** @type {string} */ start) => iso(addDays(parseDate(start), periodLength(period, days) - 1));
  let start = periodStart(period, anchor || today);
  if (lastDay(start) < today) start = periodStart(period, today);
  return { start, from: start < today ? today : start, to: lastDay(start) };
}

/**
 * The period a date name stands for, as the date bar shows it.
 *
 * @param {DateName} name
 * @param {string} today
 * @returns {{ period: Period, day: string }} day: a day in it.
 */
export function namedPeriod(name, today) {
  if (name === "weekend") return { period: "weekend", day: today };
  if (name === "week") return { period: "period", day: today };
  return { period: "day", day: name === "tomorrow" ? iso(addDays(parseDate(today), 1)) : today };
}

/**
 * @param {DateName} name
 * @param {string} today
 * @returns {{ from: string, to: string }} The days of a date name.
 */
export function namedRange(name, today) {
  const { period, day } = namedPeriod(name, today);
  const { from, to } = periodRange(period, day, today, DEFAULT_DAYS);
  return { from, to };
}

/**
 * @param {string} from
 * @param {string} to
 * @returns {number} Days from one day to the other, both included.
 */
export function dayCount(from, to) {
  // Rounded: a day on which the clock changes has 23 or 25 hours.
  return Math.round((parseDate(to).getTime() - parseDate(from).getTime()) / (DAY_MINUTES * 60_000)) + 1;
}

/**
 * The period after one of its two date fields changed: from today on, the last
 * day never before the first one and at most MAX_DAYS. A first day after the
 * last one takes the last one along, so that the length stays.
 *
 * @param {"from" | "to"} field The one that changed.
 * @param {string} value Its day.
 * @param {{ from: string, to: string }} range The period before the change.
 * @param {string} today
 * @returns {{ from: string, to: string }}
 */
export function editRange(field, value, range, today) {
  const lastOf = (/** @type {string} */ day, /** @type {number} */ days) => iso(addDays(parseDate(day), days - 1));
  let { from, to } = range;
  if (field === "from") {
    from = value < today ? today : value;
    if (to < from) to = lastOf(from, dayCount(range.from, range.to));
  } else {
    to = value < from ? from : value;
  }
  const latest = lastOf(from, MAX_DAYS);
  return { from, to: to > latest ? latest : to };
}

/**
 * The period after one of the date fields changed. A day or a weekend is the
 * one around the new date; for the two ends of a free period see editRange.
 *
 * @param {Period} period
 * @param {"from" | "to"} field The one that changed.
 * @param {string} value Its day.
 * @param {{ from: string, to: string }} range The period before the change.
 * @param {string} today
 * @returns {{ from: string, to: string }}
 */
export function editPeriod(period, field, value, range, today) {
  if (period === "period") return editRange(field, value, range, today);
  const { from, to } = periodRange(period, value < today ? today : value, today);
  return { from, to };
}

/**
 * Day to jump to for one step back or forward.
 *
 * @param {Period} period
 * @param {{ start: string, from: string }} range The current one.
 * @param {1 | -1} dir
 * @param {number} [days] Length of a free period.
 * @returns {string}
 */
export function stepDay(period, range, dir, days = DEFAULT_DAYS) {
  const step = period === "weekend" ? 7 : periodLength(period, days);
  return iso(addDays(parseDate(dir > 0 ? range.start : range.from), dir * step));
}
