/* openLitfass – texts of the front end
   Every text a visitor can see comes from here: t("list.savedHeading"). The
   key is always written out, so that i18n.test.js finds missing and unused
   ones. A new language needs a file like strings.de.js and an entry in
   CATALOGUES. Addresses (#gemerkt, ?kategorie=) are not texts. */
import { DE } from "./strings.de.js";

const FALLBACK = "de";
const CATALOGUES = { [FALLBACK]: DE };

/**
 * Picks the language of the page. A page in a language without a catalogue
 * stays German as a whole, so that dates do not differ from the texts.
 *
 * @param {string | undefined} lang <html lang>
 * @param {Record<string, object>} [catalogues]
 * @returns {{ language: string, locale: string }} locale is for Intl.
 */
export function pickLanguage(lang, catalogues = CATALOGUES) {
  try {
    const locale = new Intl.Locale(lang || FALLBACK);
    if (Object.hasOwn(catalogues, locale.language)) return { language: locale.language, locale: locale.toString() };
  } catch { /* not a language tag */ }
  return { language: FALLBACK, locale: FALLBACK };
}

/**
 * @param {string} locale
 * @param {Record<string, string>} catalogue
 * @param {Record<string, string>} fallback
 * @returns {(key: string, params?: Record<string, string | number>) => string}
 */
export function createTranslator(locale, catalogue, fallback) {
  const plurals = new Intl.PluralRules(locale);
  return (key, params = {}) => {
    const plural = typeof params.count === "number" ? `${key}.${plurals.select(params.count)}` : key;
    const text = catalogue[plural] ?? catalogue[`${key}.other`] ?? catalogue[key] ??
      fallback[plural] ?? fallback[`${key}.other`] ?? fallback[key] ?? key;
    return text.replace(/\{(\w+)\}/g, (placeholder, name) => String(params[name] ?? placeholder));
  };
}

const page = pickLanguage(globalThis.document?.documentElement.lang);

/** Locale for Intl. */
export const locale = page.locale;

/**
 * Text for a key. The result is plain text: escape it, or the parameters,
 * before it goes into HTML when they come from data.
 *
 * @type {(key: string, params?: Record<string, string | number>) => string}
 *   A numeric "count" chooses between key.one and key.other.
 */
export const t = createTranslator(page.locale,
  /** @type {Record<string, Record<string, string>>} */ (CATALOGUES)[page.language], DE);
