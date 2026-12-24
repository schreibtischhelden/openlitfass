/* openLitfass – event image from the source (#70)
   A placeholder .event-image[data-src] loads the image directly from the
   organiser's server; openLitfass never copies it. The setting "images"
   (device-settings.js) decides when: "click" (default) shows a button first, "auto"
   loads at once, "off" shows nothing. Before that no request goes to a third
   party. referrerpolicy="no-referrer": the other server does not learn which
   page requested the image. No crossorigin, because most servers send no
   CORS headers; whether the browser sends cookies of the other server
   depends on its settings. Used by the app and the static event pages. */
import { settings } from "../device-settings.js";
import { t } from "../i18n.js";
import { ICON, svg } from "../icons.js";
import { html, setHtml } from "../lib/html.js";
import { moveLostFocus } from "./focus.js";

/** @param {Element} box */
function source(box) {
  try {
    const u = new URL(box.getAttribute("data-src") || "");
    return u.protocol === "https:" ? u : null;
  } catch {
    return null;
  }
}

/**
 * @param {HTMLElement} box
 * @param {URL} u
 */
function show(box, u) {
  const img = document.createElement("img");
  img.alt = box.getAttribute("data-alt") || "";
  img.decoding = "async";
  img.referrerPolicy = "no-referrer";
  img.addEventListener("error", () => {
    moveLostFocus(() => {
      box.hidden = true;
      box.replaceChildren();
    }, () => box.closest("article, main")?.querySelector("h1"));
  });
  img.src = u.href;
  const credit = document.createElement("figcaption");
  credit.className = "event-image__credit";
  credit.textContent = t("image.credit", { host: u.hostname });
  box.replaceChildren(img, credit);
  box.classList.add("is-loaded");
}

/** @param {HTMLElement} box */
function mount(box) {
  if (box.getAttribute("data-mounted")) return;
  const u = source(box);
  const mode = settings.get("images");
  if (!u || mode === "off") return;
  box.setAttribute("data-mounted", "1");
  box.hidden = false;
  if (mode === "auto") {
    show(box, u);
    return;
  }
  setHtml(box, html`
    <button type="button" class="btn event-image__load">${svg(ICON.image)} ${t("image.load", { host: u.hostname })}</button>
    <p class="event-image__note">${t("image.note")}</p>`);
  // The image takes the place of the button, also for the keyboard focus.
  /** @type {HTMLButtonElement} */ (box.querySelector("button")).addEventListener("click", () => {
    moveLostFocus(() => show(box, u), () => box.querySelector("img"));
  });
}

/**
 * Fills every image placeholder below root.
 *
 * @param {ParentNode} root
 */
export function mountImages(root) {
  for (const box of /** @type {NodeListOf<HTMLElement>} */ (root.querySelectorAll(".event-image[data-src]"))) mount(box);
}
