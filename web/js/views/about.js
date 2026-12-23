/* openLitfass – page about the instance, and the footer */
import { t } from "../i18n.js";
import { relativeTime } from "../lib/format.js";
import { escapeHtml } from "../lib/html.js";
import { el, state } from "../state.js";
import { extLink, siteLink } from "../ui/markup.js";

// The software itself, whatever the instance.
const CORE_HOMEPAGE = "https://openlitfass.org";
const CORE_ISSUES_URL = "https://github.com/schreibtischhelden/openlitfass/issues";

/** @param {SourceInfo} source */
function sourceHtml({ name, label, homepage, lastSuccess }) {
  const text = escapeHtml(name === "inbox" ? t("event.enteredByHand") : label);
  const when = lastSuccess ? `<small>${t("event.updated", { when: relativeTime(new Date(lastSuccess)) })}</small>` : "";
  return `<li><span>${homepage ? extLink(homepage, text) : text}</span>${when}</li>`;
}

// GitHub offers a form each for bugs and ideas, other trackers get one link.
/**
 * @param {string} title
 * @param {string} url
 */
function feedbackHtml(title, url) {
  const base = String(url).trim().replace(/\/+$/, "");
  const links = [extLink(base, t("about.feedbackAll"))];
  if (/^https:\/\/github\.com\/[^/]+\/[^/]+\/issues$/i.test(base)) {
    links.unshift(
      extLink(`${base}/new?template=bug.yml`, t("about.feedbackBug")),
      extLink(`${base}/new?template=feature.yml`, t("about.feedbackFeature"))
    );
  }
  return `<div class="feedback"><h3>${escapeHtml(title)}</h3><p>${links.join("")}</p></div>`;
}

/** Draws the page. */
export function renderAbout() {
  const { site } = state;
  const paragraphs = String(site.about || site.description || "").split(/\n\s*\n/).filter(Boolean);
  const sources = [...state.sources.values()].map(sourceHtml).join("");
  el.viewAbout.innerHTML =
    `<h1>${escapeHtml(site.name || document.title)}</h1>` +
    paragraphs.map((text) => `<p>${escapeHtml(text)}</p>`).join("") +
    (site.submitUrl ? `<h2>${t("about.submit")}</h2><p>${siteLink(site.submitUrl, t("about.submitButton"), "btn")}</p>` : "") +
    (sources ? `<h2>${t("about.sources")}</h2><ul class="source-list">${sources}</ul>` : "") +
    `<h2>${t("about.feedback")}</h2>` +
    (site.issuesUrl ? feedbackHtml(t("about.feedbackSite"), site.issuesUrl) : "") +
    feedbackHtml(t("about.feedbackCore"), CORE_ISSUES_URL) +
    `<p style="margin-top:var(--space-5)"><small>${extLink(CORE_HOMEPAGE, t("about.poweredBy"))}</small></p>`;
}

/** Fills the footer of the page. */
export function renderFooter() {
  const { imprintUrl, privacyUrl, version } = state.site;
  el.footer.innerHTML =
    (imprintUrl ? siteLink(imprintUrl, t("about.imprint")) : "") +
    (privacyUrl ? siteLink(privacyUrl, t("about.privacy")) : "") +
    `<a href="#ueber">${t("about.label")}</a><a href="#einstellungen">${t("settings.label")}</a>` +
    (version ? `<span class="site-footer__version">openLitfass ${escapeHtml(version)}</span>` : "");
}
