/* openLitfass – dates, times, prices and sizes as text
   Names and numbers come from Intl, patterns from the catalogue. */
import { locale, t } from "../i18n.js";
import { addDays, iso, parseDate, shownEnd } from "./dates.js";

const dateFormat = (/** @type {Intl.DateTimeFormatOptions} */ options) => new Intl.DateTimeFormat(locale, options);
const weekdayLong = dateFormat({ weekday: "long" });
const weekdayShort = dateFormat({ weekday: "short" });
const monthShort = dateFormat({ month: "short" });
const fullDate = dateFormat({ weekday: "long", day: "numeric", month: "long", year: "numeric" });
const dayAndMonth = dateFormat({ day: "2-digit", month: "2-digit" });
const numericDate = dateFormat({ day: "2-digit", month: "2-digit", year: "numeric" });

const oneDecimal = new Intl.NumberFormat(locale, { minimumFractionDigits: 1, maximumFractionDigits: 1, useGrouping: false });
const euroFormat = (/** @type {number} */ digits) => new Intl.NumberFormat(locale, {
  style: "currency", currency: "EUR", minimumFractionDigits: digits, maximumFractionDigits: digits
});
const wholeEuro = euroFormat(0);
const euroCents = euroFormat(2);

// "23. Dez". The combined Intl format would add a full stop to some months.
/** @param {Date} d */
function shortDate(d) {
  return t("date.short", { day: d.getDate(), month: monthShort.format(d) });
}

/**
 * @param {string} day
 * @param {Date} now
 * @returns {string} "Heute", "Morgen", else the weekday: "Mi"
 */
export function dayWord(day, now) {
  if (day === iso(now)) return t("date.today");
  return day === iso(addDays(now, 1)) ? t("date.tomorrow") : weekdayShort.format(parseDate(day));
}

/**
 * Heading of a day: "Heute · Mi 23. Dez".
 *
 * @param {string} day
 * @param {Date} now
 * @returns {string}
 */
export function dayHeading(day, now) {
  const d = parseDate(day);
  const base = t("date.weekdayAndShort", { weekday: weekdayShort.format(d), date: shortDate(d) });
  if (day === iso(now)) return `${t("date.today")} · ${base}`;
  if (day === iso(addDays(now, 1))) return `${t("date.tomorrow")} · ${base}`;
  return base;
}

/**
 * @param {string} day
 * @returns {string} "Mittwoch, 23. Dezember 2026"
 */
export function longDate(day) { return fullDate.format(parseDate(day)); }

/**
 * @param {string} day
 * @returns {string} "23.12.2026"
 */
export function dateText(day) { return numericDate.format(parseDate(day)); }

/**
 * Label of a period. Always the same length, so that the arrows next to it
 * stay in place.
 *
 * @param {import("./dates.js").Period} period
 * @param {{ start: string, from: string, to: string }} range
 * @returns {string} "Mi, 23.12.", "23.12.–29.12."
 */
export function rangeText(period, { start, from, to }) {
  const text = (/** @type {string} */ day) => dayAndMonth.format(parseDate(day));
  if (period === "day") return t("date.weekdayAndDay", { weekday: weekdayShort.format(parseDate(start)), date: text(start) });
  return from === to ? text(to) : `${text(from)}–${text(to)}`;
}

/**
 * @param {{ startTime?: string, endTime?: string, assumedDuration?: number, showEstimatedEnd?: boolean }} ev
 * @returns {string} "20:00 – 22:00 Uhr"
 */
export function timeText(ev) {
  if (!ev.startTime) return t("time.allDay");
  const end = shownEnd(ev);
  return end ? t("time.range", { start: ev.startTime, end }) : t("time.at", { start: ev.startTime });
}

/**
 * @param {Date} date
 * @param {number} [now]
 * @returns {string} "vor 5 Min.", "vor 3 Std.", "am 21. Dez"
 */
export function relativeTime(date, now = Date.now()) {
  const mins = Math.round((now - date.getTime()) / 60000);
  if (mins < 60) return t("time.minutesAgo", { count: Math.max(mins, 1) });
  const hours = Math.round(mins / 60);
  if (hours < 48) return t("time.hoursAgo", { count: hours });
  return t("time.onDate", { date: shortDate(date) });
}

/** @param {number} minute */
function clockText(minute) { return `${Math.floor(minute / 60)}:${String(minute % 60).padStart(2, "0")}`; }

/**
 * @param {number} n Days from today.
 * @param {Date} now
 */
function dayName(n, now) {
  if (n === 0) return t("date.todayInline");
  return n === 1 ? t("date.tomorrowInline") : weekdayLong.format(addDays(now, n));
}

/**
 * @param {{ isOpen: boolean, change: { day: number, minute: number } | null }} status See hoursStatus.
 * @param {Date} now
 * @returns {string} "Jetzt geöffnet · bis 18:00 Uhr"
 */
export function hoursText({ isOpen, change }, now) {
  const label = isOpen ? t("hours.open") : t("hours.closed");
  if (!change) return label;
  const time = clockText(change.minute);
  const day = dayName(change.day, now);
  if (!isOpen) return `${label} · ${t("hours.opensAt", { day, time })}`;
  return `${label} · ${change.day === 0 ? t("hours.openUntil", { time }) : t("hours.openUntilDay", { day, time })}`;
}

/**
 * @param {ReturnType<typeof import("./hours.js").hoursToday>} today
 * @returns {string} "Heute geöffnet bis 18:00 Uhr", "" when nothing is known.
 */
export function hoursTodayText(today) {
  if (!today) return "";
  const { state, minute } = today;
  if (state === "closed") return t("hours.closedToday");
  if (state === "over") return t("hours.overToday");
  if (minute === undefined) return t("hours.openToday");
  const time = clockText(minute);
  return state === "open" ? t("hours.openTodayUntil", { time }) : t("hours.openTodayFrom", { time });
}

/**
 * The address without the name of the place in front, which some sources
 * repeat there.
 *
 * @param {string} address
 * @param {string} name
 * @returns {string} "Musterstraße 1, 99999 Musterstadt"; "" when it is only the name.
 */
export function addressWithoutName(address, name) {
  const text = address.trim();
  const start = name.trim().toLowerCase();
  if (!start) return text;
  if (text.toLowerCase() === start) return "";
  return text.toLowerCase().startsWith(`${start},`) ? text.slice(start.length + 1).trim() : text;
}

// Same rule as the static pages (priceText in internal/site): whole euros without decimals,
// otherwise always two.
/** @param {number} v */
function euro(v) {
  return Math.round(v * 100) % 100 === 0 ? wholeEuro.format(v) : euroCents.format(v);
}

/**
 * Price of an event, cases as in the back end (model.Price). Advance sale and
 * door price win over the price without a kind: the back end never sets both,
 * older or foreign data might.
 *
 * @param {Partial<Price> | null | undefined} price
 * @returns {string} "Kostenlos", "12 €", "VVK 11,34 € · AK 15 €"; "" when
 *   nothing is known.
 */
export function priceText(price) {
  if (!price) return "";
  if (price.free) return t("attribute.free");
  const parts = [];
  if (Number.isFinite(price.advance)) parts.push(t("price.advance", { price: euro(/** @type {number} */ (price.advance)) }));
  if (Number.isFinite(price.door)) parts.push(t("price.door", { price: euro(/** @type {number} */ (price.door)) }));
  if (parts.length) return parts.join(" · ");
  return Number.isFinite(price.amount) ? euro(/** @type {number} */ (price.amount)) : "";
}

/**
 * Coarse enough that nobody can tell the exact position from it, fine enough
 * for the way.
 *
 * @param {number | null} km
 * @returns {string} "350 m", "2,4 km", "12 km"; "" for an invalid distance.
 */
export function distanceText(km) {
  if (km === null || !Number.isFinite(km) || km < 0) return "";
  if (km < 0.1) return t("distance.under100m");
  const metres = Math.round((km * 1000) / 50) * 50;
  if (metres < 1000) return t("distance.metres", { value: metres });
  const tenths = Math.round(km * 10) / 10;
  return t("distance.kilometres", { value: tenths < 10 ? oneDecimal.format(tenths) : Math.round(km) });
}

/**
 * @param {number} bytes
 * @returns {string} "512 Byte", "1,5 KB"
 */
export function sizeText(bytes) {
  return bytes < 1024 ? t("storage.bytes", { value: bytes }) : t("storage.kilobytes", { value: oneDecimal.format(bytes / 1024) });
}
