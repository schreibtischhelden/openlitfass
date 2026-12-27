/* openLitfass – page about the instance, and the footer */
import { addressOf } from "../address.js";
import { t } from "../i18n.js";
import { ICON, svg } from "../icons.js";
import { subscribeOptions } from "../lib/feeds.js";
import { relativeTime } from "../lib/format.js";
import { html, setHtml } from "../lib/html.js";
import { $, el, feeds, siteName, state } from "../state.js";
import { contentLang, extLink, inContent, siteLink } from "../ui/markup.js";
import { openSubscribe } from "../ui/share.js";
import { settingsHtml, syncSettings } from "./settings.js";

// The software itself, whatever the instance.
const CORE_HOMEPAGE = "https://openlitfass.org";

function introHtml() {
  const { site } = state;
  const paragraphs = String(site.about || site.description || "").split(/\n\s*\n/).filter(Boolean);
  const buttons = [
    feeds() ? html`<button type="button" class="btn" id="aboutSubscribe">${svg(ICON.calendarPlus)} ${t("about.subscribe")}</button>` : "",
    site.submitUrl ? siteLink(site.submitUrl, t("about.submitButton"), "btn") : ""
  ].filter(Boolean);
  return html`<h1${contentLang()}>${siteName()}</h1>
    ${paragraphs.map((text) => html`<p${contentLang()}>${text}</p>`)}
    ${buttons.length ? html`<div class="btn-row">${buttons}</div>` : ""}`;
}

/** @param {SourceInfo} source */
function sourceHtml({ name, label, homepage, lastSuccess }) {
  const text = name === "inbox" ? t("event.enteredByHand") : inContent(label);
  const when = lastSuccess ? html`<small>${t("event.updated", { when: relativeTime(new Date(lastSuccess)) })}</small>` : "";
  return html`<li><span>${homepage ? extLink(homepage, text) : text}</span>${when}</li>`;
}

function sourcesHtml() {
  const sources = [...state.sources.values()];
  if (!sources.length) return "";
  const updated = state.generatedAt
    ? html` <small>${t("event.updated", { when: relativeTime(state.generatedAt) })}</small>` : "";
  return html`<details class="disclosure"><summary><span>${t("about.sourceCount", { count: sources.length })}${updated}</span></summary>
    <ul class="source-list">${sources.map(sourceHtml)}</ul></details>`;
}

// GitHub offers a form each for mistakes and ideas, other trackers get one link.
/** @param {string} url */
function feedbackLinks(url) {
  const base = url.trim().replace(/\/+$/, "");
  if (!/^https:\/\/github\.com\/[^/]+\/[^/]+\/issues$/i.test(base)) return [extLink(base, t("about.feedback"))];
  return [
    extLink(`${base}/new?template=bug.yml`, t("about.feedbackMistake")),
    extLink(`${base}/new?template=feature.yml`, t("about.feedbackIdea"))
  ];
}

function legalLinks() {
  const { imprintUrl, privacyUrl } = state.site;
  return [
    imprintUrl ? siteLink(imprintUrl, t("about.imprint")) : "",
    privacyUrl ? siteLink(privacyUrl, t("about.privacy")) : ""
  ].filter(Boolean);
}

/** Draws the page. It ends with the links of the footer, which router.js hides here. */
export function renderAbout() {
  const { issuesUrl, version } = state.site;
  const links = [...legalLinks(), ...(issuesUrl ? feedbackLinks(issuesUrl) : [])];
  setHtml(el.viewAbout, html`
    ${introHtml()}
    ${sourcesHtml()}
    ${settingsHtml()}
    ${links.length ? html`<p class="about__links">${links}</p>` : ""}
    <p class="about__core">${extLink(CORE_HOMEPAGE, t("about.poweredBy"))}${version ? ` ${version}` : ""}</p>`);
  syncSettings();
  $("aboutSubscribe")?.addEventListener("click", () =>
    openSubscribe(subscribeOptions(feeds(), state.categoriesOn, t("subscribe.all"))));
}

/** Fills the footer of the page. */
export function renderFooter() {
  const { version } = state.site;
  setHtml(el.footer, html`${legalLinks()}<a class="site-footer__nav" href="${addressOf("about")}">${t("about.label")}</a><a class="site-footer__nav" href="${addressOf("settings")}">${t("settings.label")}</a>${
    version ? html`<span class="site-footer__version">openLitfass ${version}</span>` : ""}`);
}
