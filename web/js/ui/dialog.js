/* openLitfass – modal dialogs */
import { t } from "../i18n.js";
import { html } from "../lib/html.js";

/**
 * @param {string} id
 * @param {string} headingId Heading inside the dialog, its name.
 * @returns {HTMLDialogElement} Empty and closed, at the end of the page.
 */
export function createDialog(id, headingId) {
  const dialog = document.createElement("dialog");
  dialog.id = id;
  dialog.className = "dialog";
  dialog.setAttribute("aria-labelledby", headingId);
  document.body.appendChild(dialog);
  return dialog;
}

/** @param {HTMLDialogElement} dialog */
export function openDialog(dialog) {
  if (typeof dialog.showModal === "function") dialog.showModal();
  else dialog.setAttribute("open", "");
}

/** @returns {import("../lib/html.js").Html} */
export const closeButton = () => html`<form method="dialog"><button class="btn">${t("common.close")}</button></form>`;
