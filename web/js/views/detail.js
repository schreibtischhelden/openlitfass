/* openLitfass – one event */
import { listAddress, open, placeAddress } from "../address.js";
import { t } from "../i18n.js";
import { ICON, svg } from "../icons.js";
import { eventIcsPath } from "../lib/feeds.js";
import { addressWithoutName, distanceText, longDate, priceText, relativeTime, timeText } from "../lib/format.js";
import { html, joinHtml, linkify, safeUrl, setHtml } from "../lib/html.js";
import { languageOf } from "../lib/translations.js";
import { $, distanceTo, el, feeds, matchingEvents, saved, savedEvents, state, todayISO, upcomingAt } from "../state.js";
import { cancelLabel, categoryLabel, toggleStar } from "../ui/cards.js";
import { focusKey, restoreFocus } from "../ui/focus.js";
import { contentLang, eventImage, extLink, inContent, labelledFact, mapSnippet, mountExternal, textLink } from "../ui/markup.js";
import { shareEvent } from "../ui/share.js";

// Order as in the view the event was opened from: the list with its filters
// (beyond the period), the saved events or the page of a place. When the event is
// not in there (a link from outside), all upcoming events.
/** @param {CalendarEvent} ev */
function sequence(ev) {
  const place = state.detailFrom === "place" && state.placeById.get(state.placeId);
  let events = matchingEvents;
  if (state.detailFrom === "saved") events = savedEvents;
  else if (place) events = () => upcomingAt(place);
  const found = events();
  if (found.includes(ev)) return found;
  const today = todayISO();
  return state.events.filter((e) => e.date >= today);
}

/**
 * Events before and after an event.
 *
 * @param {CalendarEvent} ev
 * @returns {{ previous: CalendarEvent | null, next: CalendarEvent | null }}
 */
export function neighbours(ev) {
  const events = sequence(ev);
  const i = events.indexOf(ev);
  if (i < 0) return { previous: null, next: null };
  return { previous: events[i - 1] || null, next: events[i + 1] || null };
}

/**
 * @param {string} id
 * @param {string[]} icon
 * @param {string} label
 * @param {CalendarEvent | null} target
 */
function navButton(id, icon, label, target) {
  return html`<button type="button" class="icon-btn detail__nav" id="${id}"${target ? "" : " disabled"}
    aria-label="${target ? `${label}: ${target.title}` : label}" title="${label}">${svg(icon)}</button>`;
}

/** @param {CalendarEvent} ev */
function pagingHtml(ev) {
  const { previous, next } = neighbours(ev);
  return html`${navButton("detailPrev", ICON.back, t("event.previous"), previous)}${
    navButton("detailNext", ICON.forward, t("event.next"), next)}`;
}

/** @param {CalendarEvent} ev */
function barHtml(ev) {
  const isSaved = saved.has(ev.id);
  const action = isSaved ? t("event.unsave") : t("event.save");
  return html`<div class="detail__bar">
    <button type="button" class="detail__back" id="detailBack">${svg(ICON.back)} ${t("event.back")}</button>
    <div class="detail__actions">
      <span class="detail__paging" id="detailPaging">${pagingHtml(ev)}</span>
      <button type="button" class="icon-btn star-btn${isSaved ? " is-active" : ""}" id="detailStar" data-star="${ev.id}" aria-pressed="${isSaved}"
        aria-label="${action}" title="${action}">${svg(ICON.star)}</button></div></div>`;
}

/** @param {CalendarEvent} ev */
function noticeHtml(ev) {
  if (ev.cancelled) {
    return html`<div class="cancelled-notice" id="detailNotice" role="status"><strong>${cancelLabel(ev)}</strong> ${
      ev.postponed ? t("event.postponedNotice") : t("event.cancelledNotice")}</div>`;
  }
  if (!ev.soldOut) return "";
  return html`<p class="soldout-notice" id="detailNotice" role="status"><span class="soldout-badge">${t("event.soldOut")}</span> ${t("event.soldOutNotice")}</p>`;
}

/** @param {CalendarEvent} ev */
function placeOf(ev) { return ev.placeId ? state.placeById.get(ev.placeId) : undefined; }

/** @param {CalendarEvent} ev */
function placeName(ev) { return ev.location?.name || placeOf(ev)?.name || ""; }

// The name once, as a link to the page of the place, and the address in one line.
/** @param {CalendarEvent} ev */
function placeHtml(ev) {
  const place = placeOf(ev);
  const name = placeName(ev);
  const address = addressWithoutName(ev.location?.address || place?.address || "", name);
  const distance = distanceText(distanceTo(ev));
  const nameLanguage = ev.location?.name ? languageOf(ev) : undefined;
  const addressLanguage = ev.location?.address ? languageOf(ev) : undefined;
  return [
    name && place ? html`<a href="${placeAddress(place.id)}"${contentLang(nameLanguage)}>${name}</a>` : inContent(name, nameLanguage),
    address ? html`<span class="fact-line"${contentLang(addressLanguage)}>${address}</span>` : "",
    distance ? html`<small class="fact-line">${t("distance.away", { distance })}</small>` : ""
  ];
}

/** @param {CalendarEvent} ev */
function registrationText(ev) {
  if (!ev.ticketRequired) return ev.registrationRequired ? t("fact.registrationNeeded") : t("fact.registrationNotNeeded");
  return ev.registrationRequired ? `${t("fact.registrationNeeded")} · ${t("attribute.ticket")}` : t("attribute.ticket");
}

/** @param {CalendarEvent} ev */
function hasPlace(ev) { return Boolean(placeName(ev) || ev.location?.address); }

// Many venues are their own organiser: the name is already in the place block.
/** @param {CalendarEvent} ev */
function otherOrganiser(ev) {
  const organiser = (ev.organizer || "").trim();
  return organiser.toLowerCase() === placeName(ev).trim().toLowerCase() ? "" : organiser;
}

/**
 * The facts of an event, always in the same order; what is unknown has no line.
 *
 * @param {CalendarEvent} ev
 * @returns {import("../lib/html.js").Html}
 */
export function factsHtml(ev) {
  const price = priceText(ev.price);
  const organiser = otherOrganiser(ev);
  return html`<dl class="fact-list">${[
    labelledFact(ICON.clock, t("fact.when"), html`${longDate(ev.date)}<span class="fact-line">${timeText(ev)}</span>`),
    hasPlace(ev) ? labelledFact(ICON.pin, t("fact.place"), placeHtml(ev)) : "",
    price ? labelledFact(ICON.coin, t("fact.price"), price) : "",
    labelledFact(ICON.ticket, t("fact.registration"), registrationText(ev)),
    ev.familyFriendly ? labelledFact(ICON.family, t("fact.suitableFor"), t("attribute.family")) : "",
    organiser ? labelledFact(ICON.users, t("fact.organiser"), inContent(organiser, languageOf(ev))) : ""
  ]}</dl>`;
}

// Coordinates from the source, otherwise those of the recognised place.
/** @param {CalendarEvent} ev */
function mapHtml(ev) {
  const { lat, lng, address } = ev.location || {};
  const label = placeName(ev) || address;
  if (lat != null && lng != null) return mapSnippet(Number(lat), Number(lng), label);
  const place = placeOf(ev);
  return place ? mapSnippet(Number(place.lat), Number(place.lon), label) : "";
}

// Without a link of its own an event gets one to this site (baseUrl/#id)
// from the back end; a button for it would lead in a circle.
/** @param {string} url */
function isSelfLink(url) {
  const base = (state.site.baseUrl || "").replace(/\/+$/, "");
  return (base && url.startsWith(`${base}/#`));
}

/** @param {CalendarEvent} ev */
function buttonsHtml(ev) {
  const ics = eventIcsPath(feeds(), ev.id);
  return html`<div class="btn-row">
    ${ics ? html`<a class="btn" id="detailIcs" href="${safeUrl(ics)}" download="${ev.id}.ics">${svg(ICON.calendarPlus)} ${t("event.addToCalendar")}</a>` : ""}
    <button type="button" class="btn" id="detailShare">${svg(ICON.share)} ${t("event.share")}</button></div>
    ${ev.url && !isSelfLink(ev.url)
      ? html`<div class="btn-row">${extLink(ev.url, t("event.toOrganiser"), "btn btn--primary")}</div>`
      : ""}`;
}

// The same event can come from several sources (merged by the back end); the
// one shown is the first.
/** @param {CalendarEvent} ev */
function sourceHtml(ev) {
  const names = /** @type {string[]} */ ((ev.sources?.length ? ev.sources : [ev.source]).filter(Boolean));
  const labels = new Map(names.map((name) => {
    const label = name === "inbox" ? t("event.enteredByHand") : state.sources.get(name)?.label ?? name;
    return [label, name === "inbox" ? label : inContent(label)];
  }));
  const parts = [];
  if (labels.size) parts.push(html`${names.length > 1 ? t("event.sources") : t("event.source")}: ${joinHtml([...labels.values()], ", ")}`);
  if (state.generatedAt) parts.push(t("event.updated", { when: relativeTime(state.generatedAt) }));
  return parts.length ? html`<p class="detail__source">${joinHtml(parts, " · ")}</p>` : "";
}

/**
 * Draws the buttons to the events before and after again: opened from
 * the saved events, those are the saved ones. A focused button keeps the focus.
 *
 * @param {CalendarEvent} ev
 */
export function syncPaging(ev) {
  const bar = $("detailPaging");
  const key = focusKey(bar);
  setHtml(bar, pagingHtml(ev));
  if (key) restoreFocus(bar, key);
}

/** @param {CalendarEvent} ev */
export function renderDetail(ev) {
  // The focus moves to the heading, which is below the notice.
  const notice = noticeHtml(ev);
  setHtml(el.viewDetail, html`${barHtml(ev)}${notice}${categoryLabel(ev.category)}
    <h1 class="detail__title${ev.cancelled ? " is-cancelled" : ""}"${contentLang(languageOf(ev, "title"))}${notice ? html` aria-describedby="detailNotice"` : ""}>${ev.title}</h1>
    ${eventImage(ev)}${factsHtml(ev)}${mapHtml(ev)}
    ${ev.description ? html`<p class="detail__desc"${contentLang(languageOf(ev, "description"))}>${linkify(ev.description, textLink(languageOf(ev, "description")))}</p>` : ""}
    ${buttonsHtml(ev)}${sourceHtml(ev)}`);
  $("detailBack").addEventListener("click", () => {
    // Back keeps the scroll position of the list.
    if (state.cameFromList && history.length > 1) history.back();
    else open(listAddress());
  });
  $("detailStar").addEventListener("click", (e) => {
    toggleStar(/** @type {HTMLElement} */ (e.currentTarget));
    syncPaging(ev);
  });
  $("detailShare").addEventListener("click", () => shareEvent(ev));
  mountExternal(el.viewDetail);
}
