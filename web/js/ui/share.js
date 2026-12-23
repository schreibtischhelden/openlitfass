/* openLitfass – sharing events and places, subscribing to calendars
   build-site writes the .ics files and lists them in data/site.json under
   "feeds" (lib/feeds.js). */
import { t } from "../i18n.js";
import { ICON, svg } from "../icons.js";
import { dayHeading } from "../lib/format.js";
import { escapeHtml } from "../lib/html.js";
import { instanceNow } from "../state.js";
import { cancelLabel } from "./cards.js";
import { toast } from "./toast.js";

const pageUrl = () => location.href.split("#")[0];

// Without a clipboard the toast shows the link itself.
/** @param {string} url */
function copyLink(url) {
  if (!navigator.clipboard?.writeText) { toast(url); return; }
  navigator.clipboard.writeText(url).then(() => toast(t("common.linkCopied")), () => toast(url));
}

/**
 * @param {string} title
 * @param {string} text
 * @param {string} hash
 */
function shareLink(title, text, hash) {
  const url = `${pageUrl()}#${hash}`;
  if (!navigator.share) { copyLink(url); return; }
  // Rejects when the visitor closes the share sheet; nothing to report.
  navigator.share({ title, text, url }).catch(() => {});
}

/**
 * Shares the link of the app; the static pages share their own address.
 *
 * @param {CalendarEvent} ev
 */
export function shareEvent(ev) {
  const status = ev.cancelled ? `${cancelLabel(ev)}: ` : ev.soldOut ? `${t("event.soldOut")}: ` : "";
  const when = dayHeading(ev.date, instanceNow()) + (ev.startTime ? `, ${ev.startTime}` : "");
  shareLink(ev.title, `${status}${ev.title} · ${when}`, encodeURIComponent(ev.id));
}

/** @param {Place} place */
export function sharePlace(place) {
  shareLink(place.name, [place.type, place.address].filter(Boolean).join(" · "), `ort/${encodeURIComponent(place.id)}`);
}

function createDialog() {
  const dialog = document.createElement("dialog");
  dialog.id = "subscribeDialog";
  dialog.className = "subscribe-dialog";
  dialog.setAttribute("aria-labelledby", "subscribeHead");
  document.body.appendChild(dialog);
  dialog.addEventListener("click", (e) => {
    // The dialog itself is only hit outside its content.
    if (e.target === dialog) { dialog.close(); return; }
    const copy = /** @type {HTMLElement | null} */ (/** @type {Element} */ (e.target).closest("[data-copy]"));
    if (copy) copyLink(/** @type {string} */ (copy.dataset.copy));
  });
  return dialog;
}

/** @param {{ label: string, path: string }} option */
function feedHtml({ label, path }) {
  const url = new URL(path, pageUrl()).href;
  const webcal = url.replace(/^https?:/i, "webcal:");
  return `<section class="subscribe-feed"><h3>${escapeHtml(label)}</h3><div class="btn-row">` +
    `<a class="btn btn--primary" href="${escapeHtml(webcal)}">${svg(ICON.calendarPlus)} ${t("subscribe.open")}</a>` +
    `<button type="button" class="btn" data-copy="${escapeHtml(url)}">${svg(ICON.share)} ${t("subscribe.copy")}</button>` +
    `</div></section>`;
}

/**
 * Opens the dialog with calendars to subscribe to.
 *
 * @param {{ label: string, path: string }[]} options
 */
export function openSubscribe(options) {
  const dialog = /** @type {HTMLDialogElement | null} */ (document.getElementById("subscribeDialog")) || createDialog();
  dialog.innerHTML =
    `<h2 id="subscribeHead">${t("subscribe.title")}</h2>` +
    `<p class="subscribe-dialog__intro">${t("subscribe.intro")}</p>` +
    options.map(feedHtml).join("") +
    `<p class="subscribe-dialog__hint">${t("subscribe.copyHint")}</p>` +
    `<form method="dialog"><button class="btn">${t("common.close")}</button></form>`;
  if (typeof dialog.showModal === "function") dialog.showModal();
  else dialog.setAttribute("open", "");
}
