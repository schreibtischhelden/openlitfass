/* openLitfass – an address that leads to nothing
   Mostly a link to an event that is over. templates/404.html says the same for
   the addresses outside the app. */
import { addressOf, listAddress } from "../address.js";
import { t } from "../i18n.js";
import { setHtml } from "../lib/html.js";
import { el, state } from "../state.js";
import { messageHtml } from "../ui/message.js";

/** @returns {import("../ui/message.js").Message & { title: string }} */
function missingMessage() {
  const showEvents = { label: t("list.showEvents"), href: listAddress() };
  const isPlace = state.missing === "place";
  if ((isPlace || state.missing === "places") && state.placesFailed) {
    return { title: t("place.loadError"), hint: t("common.loadErrorHint"), action: { label: t("common.retry"), isReload: true } };
  }
  if (isPlace) {
    const action = state.places.length ? { label: t("place.showAll"), href: addressOf("places") } : showEvents;
    return { title: t("missing.place"), hint: t("missing.placeHint"), action };
  }
  if (state.missing === "detail") return { title: t("missing.event"), hint: t("missing.eventHint"), action: showEvents };
  return { title: t("missing.page"), hint: t("missing.pageHint"), action: showEvents };
}

/** @returns {string} Name of the view for the title of the page. */
export function missingLabel() { return missingMessage().title; }

/** Draws the message for state.missing. */
export function renderMissing() { setHtml(el.viewMissing, messageHtml(missingMessage(), { isPage: true })); }
