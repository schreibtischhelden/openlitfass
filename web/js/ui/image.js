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

const ICON = '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">' +
  '<path d="M15 8h.01"/><path d="M3 6a3 3 0 0 1 3 -3h12a3 3 0 0 1 3 3v12a3 3 0 0 1 -3 3h-12a3 3 0 0 1 -3 -3v-12z"/>' +
  '<path d="M3 16l5 -5c.928 -.893 2.072 -.893 3 0l5 5"/><path d="M14 14l1 -1c.928 -.893 2.072 -.893 3 0l3 3"/></svg>';

function source(box) {
  try {
    const u = new URL(box.getAttribute("data-src") || "");
    return u.protocol === "https:" ? u : null;
  } catch {
    return null;
  }
}

function esc(s) {
  return String(s).replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));
}

function show(box, u) {
  const img = document.createElement("img");
  img.alt = box.getAttribute("data-alt") || "";
  img.decoding = "async";
  img.referrerPolicy = "no-referrer";
  img.addEventListener("error", () => {
    box.hidden = true;
    box.replaceChildren();
  });
  img.src = u.href;
  const credit = document.createElement("figcaption");
  credit.className = "event-image__credit";
  credit.textContent = `Bild: ${u.hostname}`;
  box.replaceChildren(img, credit);
  box.classList.add("is-loaded");
}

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
  box.innerHTML =
    `<button type="button" class="btn event-image__load">${ICON} Bild von ${esc(u.hostname)} laden</button>` +
    '<p class="event-image__note">Erst nach dem Klick. Dabei sieht der Server des Veranstalters deine IP-Adresse.</p>';
  box.querySelector("button").addEventListener("click", () => show(box, u));
}

/**
 * Fills every image placeholder below root.
 *
 * @param {ParentNode} root
 */
export function mountImages(root) {
  for (const box of root.querySelectorAll(".event-image[data-src]")) mount(box);
}
