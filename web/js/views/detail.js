/* openLitfass – one event */
import { t } from "../i18n.js";
import { ICON, svg } from "../icons.js";
import { eventIcsPath } from "../lib/feeds.js";
import { distanceText, longDate, priceText, relativeTime, timeText } from "../lib/format.js";
import { html, joinHtml, linkify, safeUrl, setHtml } from "../lib/html.js";
import { $, distanceTo, el, feeds, matchingEvents, saved, savedEvents, state, todayISO, upcomingAt } from "../state.js";
import { cancelLabel, categoryLabel, toggleStar } from "../ui/cards.js";
import { focusKey, restoreFocus } from "../ui/focus.js";
import { contentLang, eventImage, extLink, fact, inContent, mapSnippet, mountExternal, textLink } from "../ui/markup.js";
import { shareEvent } from "../ui/share.js";

// Order as in the view the event was opened from: the list with its filters
// (beyond the period), "Gemerkt" or the page of a place. When the event is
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

/**
 * @param {EventLocation} location
 * @param {CalendarEvent} ev
 */
function locationHtml({ name, address }, ev) {
  // The address finds more: the name is sometimes only a room.
  const mapUrl = `https://www.openstreetmap.org/search?query=${encodeURIComponent(address || name)}`;
  const distance = distanceText(distanceTo(ev));
  const place = placeOf(ev);
  const details = [
    name && address ? inContent(address) : "",
    distance ? html`<span class="event-distance">${t("distance.away", { distance })}</span>` : "",
    extLink(mapUrl, t("place.openMap")),
    place ? html`<a href="#ort/${encodeURIComponent(place.id)}">${t("place.about")}</a>` : ""
  ];
  return html`${inContent(name || address)}<small>${joinHtml(details.filter(Boolean), " · ")}</small>`;
}

const hasLocation = (/** @type {CalendarEvent} */ ev) => Boolean(ev.location?.name || ev.location?.address);

/** @param {CalendarEvent} ev */
function factsHtml(ev) {
  const price = [
    priceText(ev.price),
    ev.ticketRequired ? t("attribute.ticket") : "",
    ev.registrationRequired ? t("attribute.registration") : t("attribute.noRegistration")
  ];
  const facts = [fact(ICON.calendar, longDate(ev.date)), fact(ICON.clock, timeText(ev))];
  if (hasLocation(ev)) facts.push(fact(ICON.pin, locationHtml(ev.location, ev)));
  facts.push(fact(ICON.coin, price.filter(Boolean).join(" · ")));
  if (ev.familyFriendly) facts.push(fact(ICON.family, t("attribute.family")));
  if (ev.organizer) facts.push(fact(ICON.users, inContent(ev.organizer)));
  return html`<ul class="facts">${facts}</ul>`;
}

// Coordinates from the source, otherwise those of the recognised place.
/** @param {CalendarEvent} ev */
function mapHtml(ev) {
  if (!hasLocation(ev)) return "";
  const { lat, lng, name, address } = ev.location;
  if (lat != null && lng != null) return mapSnippet(Number(lat), Number(lng), name || address);
  const place = placeOf(ev);
  return place ? mapSnippet(Number(place.lat), Number(place.lon), name || address) : "";
}

// Without a link of its own an event gets one to this site (baseUrl/#id)
// from the back end; a button for it would lead in a circle.
/** @param {string} url */
function isSelfLink(url) {
  const base = (state.site.baseUrl || "").replace(/\/+$/, "");
  return (base && url.startsWith(`${base}/#`)) || url.startsWith("#");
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
 * "Gemerkt", those are the saved ones. A focused button keeps the focus.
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
    <h1 class="detail__title${ev.cancelled ? " is-cancelled" : ""}"${contentLang()}${notice ? html` aria-describedby="detailNotice"` : ""}>${ev.title}</h1>
    ${eventImage(ev)}${factsHtml(ev)}${mapHtml(ev)}
    ${ev.description ? html`<p class="detail__desc"${contentLang()}>${linkify(ev.description, textLink)}</p>` : ""}
    ${buttonsHtml(ev)}${sourceHtml(ev)}`);
  $("detailBack").addEventListener("click", () => {
    // Back keeps the scroll position of the list.
    if (state.cameFromList && history.length > 1) history.back();
    else location.hash = "";
  });
  $("detailStar").addEventListener("click", (e) => {
    toggleStar(/** @type {HTMLElement} */ (e.currentTarget));
    syncPaging(ev);
  });
  $("detailShare").addEventListener("click", () => shareEvent(ev));
  mountExternal(el.viewDetail);
}
