/* openLitfass – one place with its upcoming events
   build-site finds the place of each event (ev.placeId). */
import { addressOf, listAddress, open } from "../address.js";
import { t } from "../i18n.js";
import { ICON, svg } from "../icons.js";
import { iso } from "../lib/dates.js";
import { placeFeedPath } from "../lib/feeds.js";
import { dateText, hoursText } from "../lib/format.js";
import { hoursRuleOn, hoursStatus } from "../lib/hours.js";
import { html, linkify, setHtml } from "../lib/html.js";
import { languageOf } from "../lib/translations.js";
import { $, el, feeds, instanceNow, state, upcomingAt } from "../state.js";
import { cardHtml, placeFeatures, placeTypeLabel, toggleStar } from "../ui/cards.js";
import { contentLang, extLink, fact, inContent, mapSnippet, mountExternal, textLink } from "../ui/markup.js";
import { messageHtml } from "../ui/message.js";
import { openSubscribe, sharePlace } from "../ui/share.js";

const MAX_EVENTS = 30;

/** @param {Place} place */
function mapUrl({ lat, lon, address, name }) {
  if (lat || lon) return `https://www.openstreetmap.org/?mlat=${lat}&mlon=${lon}#map=17/${lat}/${lon}`;
  return `https://www.openstreetmap.org/search?query=${encodeURIComponent(address || name)}`;
}

/**
 * @param {Place} place
 * @param {Date} now
 */
function hoursStatusHtml(place, now) {
  const status = place.hoursRules?.length ? hoursStatus(place.hoursRules, now, state.holidays) : null;
  if (!status) return "";
  const holiday = state.holidays.has(iso(now)) ? ` (${t("hours.holidayToday")})` : "";
  return html`<span class="hours-status hours-status--${status.isOpen ? "open" : "closed"}">${hoursText(status, now)}${holiday}</span>`;
}

// Overview of the hours, one table per season; the current one is marked.
/** @param {Place} place */
function hoursHtml(place) {
  const now = instanceNow();
  // Written for the content language; further interface languages have their own.
  const periods = /** @type {HoursPeriod[]} */ (place.hoursViews?.[document.documentElement.lang] || place.hoursView);
  const seasons = periods.map(({ title, dates, rows }) => {
    const isCurrent = periods.length > 1 && dates?.length && hoursRuleOn({ dates }, now, false);
    const caption = title ? html`<caption>${title}${isCurrent ? ` (${t("hours.currentPeriod")})` : ""}</caption>` : "";
    const lines = rows.map((row) => html`<tr><th scope="row">${row.days || ""}</th><td>${row.times}</td></tr>`);
    return html`<table class="hours${isCurrent ? " is-current" : ""}">${caption}${lines}</table>`;
  });
  return html`${t("hours.label")}${hoursStatusHtml(place, now)}${seasons}`;
}

// Where a detail comes from (places.json "origin", checked in places/origin.go).
/**
 * @param {Place} place
 * @param {string} key JSON name of the detail.
 * @param {string} [label]
 */
function originHtml(place, key, label) {
  const origin = place.origin?.[key];
  if (!origin?.name) return "";
  const name = origin.url ? extLink(origin.url, inContent(origin.name)) : inContent(origin.name);
  const checked = /^\d{4}-\d{2}-\d{2}$/.test(origin.checked || "") ? `, ${t("place.originChecked", { date: dateText(/** @type {string} */ (origin.checked)) })}` : "";
  return html`<small class="place-origin">${label ? `${label} – ` : ""}${
    origin.unconfirmed ? html`<span class="origin-unconfirmed">${t("place.originUnconfirmed")}</span> · ` : ""}${
    t("place.origin")} ${name}${checked}</small>`;
}

/** @param {Place} place */
function factsHtml(place) {
  const map = extLink(mapUrl(place), t("place.openMap"));
  const facts = [
    fact(ICON.pin, place.address ? html`${inContent(place.address)}<small>${map}</small>${originHtml(place, "address")}` : map)
  ];
  if (place.hoursView?.length) facts.push(fact(ICON.clock, [hoursHtml(place), originHtml(place, "hours")]));
  if (place.openingHours) facts.push(fact(ICON.clock, html`${t("hours.label")}: ${inContent(place.openingHours, languageOf(place, "openingHours"))}${originHtml(place, "openingHours")}`));
  if (place.season) facts.push(fact(ICON.calendar, html`${t("place.season")}: ${inContent(place.season, languageOf(place, "season"))}${originHtml(place, "season")}`));
  return html`<ul class="facts">${facts}</ul>`;
}

/** @param {Place} place */
function buttonsHtml(place) {
  const hasFeed = Boolean(placeFeedPath(feeds(), place.id));
  return html`<div class="btn-row">
    <button type="button" class="btn" id="placeShare">${svg(ICON.share)} ${t("event.share")}</button>
    ${hasFeed ? html`<button type="button" class="btn" id="placeSubscribe">${svg(ICON.calendarPlus)} ${t("subscribe.button")}</button>` : ""}
    ${place.url ? extLink(place.url, t("place.website"), "btn btn--primary") : ""}
    </div>`;
}

/** @param {Place} place */
function eventsHtml(place) {
  const events = upcomingAt(place);
  const heading = html`<h2 class="place-events-heading">${t("place.upcoming")}${events.length ? ` (${events.length})` : ""}</h2>`;
  if (!events.length) {
    const action = { label: t("list.showEvents"), href: listAddress() };
    return html`${heading}<div class="empty-state">${messageHtml({ title: t("place.noUpcoming"), hint: t("place.noUpcomingHint"), action })}</div>`;
  }
  const now = instanceNow();
  const today = iso(now);
  const more = events.length - MAX_EVENTS;
  return html`${heading}<ul class="event-list place-events">${events.slice(0, MAX_EVENTS).map((ev) => cardHtml(ev, now, today))}</ul>
    ${more > 0 ? html`<p class="static-more">${t("place.moreEvents", { count: more })}</p>` : ""}`;
}

/** @param {Place} place */
export function renderPlace(place) {
  const origins = [
    place.description ? originHtml(place, "description", t("place.description")) : "",
    place.url ? originHtml(place, "url", t("place.website")) : ""
  ].filter(Boolean);
  setHtml(el.viewPlace, html`
    <div class="detail__bar"><button type="button" class="detail__back" id="placeBack">${svg(ICON.back)} ${t("place.all")}</button></div>
    ${placeTypeLabel(place.type)}
    <h1 class="detail__title"${contentLang()}>${place.name}</h1>
    ${placeFeatures(place.features)}
    ${factsHtml(place)}
    ${mapSnippet(Number(place.lat), Number(place.lon), place.name)}
    ${place.description ? html`<p class="detail__desc"${contentLang(languageOf(place, "description"))}>${linkify(place.description, textLink(languageOf(place, "description")))}</p>` : ""}
    ${buttonsHtml(place)}
    ${origins.length ? html`<p class="place-origins">${origins}</p>` : ""}
    ${eventsHtml(place)}`);
  $("placeBack").addEventListener("click", () => {
    if (history.length > 1 && state.cameFromPlaces) history.back();
    else open(addressOf("places"));
  });
  $("placeShare").addEventListener("click", () => sharePlace(place));
  $("placeSubscribe")?.addEventListener("click", () => openSubscribe([{ label: place.name, path: placeFeedPath(feeds(), place.id) }]));
  el.viewPlace.querySelector(".place-events")?.addEventListener("click", (e) => {
    const target = /** @type {Element} */ (e.target);
    if (target.closest(".event-card")) state.cameFromList = true; // "back" leads here again
    const star = /** @type {HTMLElement | null} */ (target.closest("[data-star]"));
    if (star) toggleStar(star);
  });
  mountExternal(el.viewPlace);
}
