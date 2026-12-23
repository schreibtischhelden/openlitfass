/* openLitfass – share button of the static event and place pages
   (templates/event.html, place.html): Web Share API, otherwise copy the link.
   Without JavaScript the button stays hidden. Shares the address of the
   page itself. */
import { t } from "../i18n.js";

/** Shows and binds the share button, if the page has one. */
export function mountShareButton() {
  const button = document.getElementById("staticShare");
  if (!button || !(navigator.share || navigator.clipboard)) return;
  const canonical = /** @type {HTMLLinkElement | null} */ (document.querySelector("link[rel=canonical]"));
  const url = canonical ? canonical.href : location.href;
  button.hidden = false;
  button.addEventListener("click", () => {
    if (navigator.share) {
      // Rejects when the visitor closes the share sheet; nothing to report.
      navigator.share({ title: document.title, url }).catch(() => {});
      return;
    }
    navigator.clipboard.writeText(url).then(
      () => { button.textContent = t("common.linkCopied"); },
      () => { button.textContent = t("common.copyFailed"); }
    );
  });
}
