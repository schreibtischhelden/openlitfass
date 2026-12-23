/* openLitfass – dates, periods and the time status of events
   Pure functions without DOM and without text. Days are strings
   (YYYY-MM-DD), which compare correctly as they are. */

/** @typedef {"tag" | "wochenende" | "woche"} Period Part of the address, never translated. */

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

// End of an event in minutes; an end before the start means "past midnight"
// and counts until the end of the day, as does an all-day event.
/** @param {{ startTime?: string, endTime?: string }} ev */
function endMinutes(ev) {
  const start = minutes(ev.startTime);
  const end = minutes(ev.endTime);
  if (start === null) return DAY_MINUTES;
  if (end === null) return start + DEFAULT_DURATION;
  return end <= start ? DAY_MINUTES : end;
}

/**
 * Time status of an event.
 *
 * @param {{ date: string, startTime?: string, endTime?: string }} ev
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
 * starts after them. When the list scrolls to the current time they would be
 * above it although they still run, so they float along with the day heading.
 *
 * @param {CalendarEvent[]} events Events of one day.
 * @param {Date} now
 * @returns {CalendarEvent[]}
 */
export function longRunning(events, now) {
  const startOf = (/** @type {CalendarEvent} */ ev) => minutes(ev.startTime) ?? -1;
  const held = events.filter((ev) => !ev.cancelled);
  return held.filter((ev) => {
    if (timeState(ev, now) !== "running") return false;
    const next = held
      .filter((n) => startOf(n) > startOf(ev))
      .reduce((a, n) => (!a || startOf(n) < startOf(a) ? n : a), /** @type {CalendarEvent | null} */ (null));
    return next !== null && endMinutes(ev) > endMinutes(next);
  });
}

/**
 * First day of the period around a day: the day itself, for a weekend its
 * Saturday (on a Sunday the one before). "woche" means seven days from the
 * chosen day, not a calendar week.
 *
 * @param {Period} period
 * @param {string} day
 * @returns {string}
 */
export function periodStart(period, day) {
  if (period !== "wochenende") return day;
  const d = parseDate(day);
  const weekday = d.getDay(); // 0 = Sunday
  return iso(addDays(d, weekday === 0 ? -1 : 6 - weekday));
}

/** @param {Period} period */
function periodLength(period) {
  return period === "woche" ? 7 : period === "wochenende" ? 2 : 1;
}

/**
 * The chosen period. It never starts before the period of today: an anchor
 * from an old link or from before midnight counts as today.
 *
 * @param {Period} period
 * @param {string} anchor A day in the period; "" = today.
 * @param {string} today
 * @returns {{ start: string, from: string, to: string }} start is the first
 *   day of the period, from the first one shown (never before today).
 */
export function periodRange(period, anchor, today) {
  const first = periodStart(period, today);
  const wanted = periodStart(period, anchor || today);
  const start = wanted < first ? first : wanted;
  const to = iso(addDays(parseDate(start), periodLength(period) - 1));
  return { start, from: start < today ? today : start, to };
}

/**
 * Day to jump to for one step back or forward.
 *
 * @param {Period} period
 * @param {{ start: string, from: string }} range The current one.
 * @param {1 | -1} dir
 * @returns {string}
 */
export function stepDay(period, range, dir) {
  const step = period === "tag" ? 1 : 7;
  return iso(addDays(parseDate(dir > 0 ? range.start : range.from), dir * step));
}
