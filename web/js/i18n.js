/* openLitfass – texts of the front end
   Every text a visitor can see comes from here: t("list.savedHeading"). The
   key is always written out, so that i18n.test.js finds missing and unused
   ones. Addresses (#gemerkt, ?kategorie=) are not texts.

   The texts are in ../locales/, one JSON file per language: flat keys by area,
   {name} placeholders, plurals as key.one and key.other, plain text without
   HTML. build-site uses the same files (backend/internal/i18n) and puts those
   of the page language into the page (<script id="texts">), with the fallbacks
   already filled in; keys starting with "backend." are only for build-site.
   Any other language is loaded when it is needed, see loadLanguage. */

/** Last language of every chain; the same as Base in backend/internal/i18n. */
export const BASE = "en";

/** @typedef {Record<string, string>} Texts */
/** @typedef {(key: string, params?: Record<string, string | number>) => string} Translate */

/**
 * What remains of a language without its last part, "" at the end. A single
 * character before the cut means nothing on its own ("en-x") and goes too.
 *
 * @param {string} tag
 */
function parent(tag) {
  return tag.slice(0, Math.max(tag.lastIndexOf("-"), 0)).replace(/-[a-z0-9]$/, "");
}

/**
 * The languages asked for a text, in this order: the language itself, what
 * remains of it without its last parts, and BASE.
 *
 * @param {string} language "en-x-pirate"
 * @returns {string[]} ["en-x-pirate", "en", BASE]
 */
export function fallbacks(language) {
  const chain = [];
  for (let tag = language.toLowerCase(); tag; tag = parent(tag)) chain.push(tag);
  return chain.includes(BASE) ? chain : [...chain, BASE];
}

/**
 * @param {string} locale For the plural rules.
 * @param {Texts} texts
 * @returns {Translate}
 */
export function createTranslator(locale, texts) {
  const plurals = new Intl.PluralRules(locale);
  return (key, params = {}) => {
    const plural = typeof params.count === "number" ? `${key}.${plurals.select(params.count)}` : key;
    const text = texts[plural] ?? texts[`${key}.other`] ?? texts[key] ?? key;
    return text.replace(/\{(\w+)\}/g, (placeholder, name) => String(params[name] ?? placeholder));
  };
}

/** @param {string} tag */
async function fetchTexts(tag) {
  const res = await fetch(new URL(`../locales/${tag}.json`, import.meta.url));
  if (res.status === 404) return null;
  if (!res.ok) throw new Error(`locales/${tag}.json: ${res.status}`);
  return /** @type {Promise<Texts>} */ (res.json());
}

/**
 * Loads another language than that of the page, with its fallbacks. sw.js
 * keeps the files for the next time without a network.
 *
 * @param {string} language
 * @param {(tag: string) => Promise<Texts | null>} [load] null: no such file.
 * @returns {Promise<{ locale: string, t: Translate }>} locale is BASE when
 *   there are no texts for the language, so that dates do not differ from them.
 */
export async function loadLanguage(language, load = fetchTexts) {
  const chain = fallbacks(language);
  const found = await Promise.all(chain.map(load));
  const own = chain.some((tag, i) => found[i] && `${language.toLowerCase()}-`.startsWith(`${tag}-`));
  const locale = own ? language : BASE;
  return { locale, t: createTranslator(locale, Object.assign({}, ...found.reverse())) };
}

// The texts of the page. Without them (a page of the instance, a unit test) a
// key stands for its text.
/** @returns {{ locale: string, texts: Texts }} */
function pageTexts() {
  const element = globalThis.document?.getElementById("texts");
  if (!element) return { locale: BASE, texts: {} };
  return { locale: validLocale(element.dataset.locale), texts: JSON.parse(element.textContent) };
}

/**
 * The locale Intl formats in. The English of the interface is British, but
 * Intl reads a bare "en" as American, and the static pages use the one English
 * catalogue for every variant.
 *
 * @param {string} tag
 */
export function formatLocale(tag) {
  return /^en\b/i.test(tag) ? "en-GB" : tag;
}

/** @param {string} [tag] From instance.json, so it may be no language tag. */
function validLocale(tag) {
  try {
    return new Intl.Locale(tag || BASE).toString();
  } catch {
    return BASE;
  }
}

const page = pageTexts();

/** Locale for Intl. */
export const locale = formatLocale(page.locale);

/**
 * Text for a key. The result is plain text: escape it, or the parameters,
 * before it goes into HTML when they come from data. A numeric "count"
 * chooses between key.one and key.other.
 */
export const t = createTranslator(page.locale, page.texts);
