/* openLitfass – texts of the content in the language of the page
   data/translations.<language>.json has the texts that exist in a further
   language, by id. They take the place of the original ones; which ones did is
   kept in "translated", as the others need a lang attribute. */

/** @typedef {{ translated?: string[], language?: string, descriptionLanguage?: string }} Translatable
 *    translated: the fields whose text is in the language of the page. */

/**
 * @template {Translatable & { id: string }} T
 * @param {T[]} items Events or places.
 * @param {Record<string, Record<string, string>>} [texts] By id, then by field.
 * @returns {T[]} The same objects where there is no text, else copies with the
 *   item of the instance as "original", for the search.
 */
export function translate(items, texts = {}) {
  return items.map((item) => {
    const own = Object.hasOwn(texts, item.id) ? texts[item.id] : undefined;
    const fields = Object.entries(own ?? {}).filter(([, text]) => text);
    return fields.length ? { ...item, ...Object.fromEntries(fields), translated: fields.map(([field]) => field), original: item } : item;
  });
}

/**
 * The language of a text of an event or a place.
 *
 * @param {Translatable} item
 * @param {string} [field]
 * @returns {string | undefined} A language tag, "" for the language of the
 *   page, undefined for that of the content of the instance.
 */
export function languageOf({ translated, language, descriptionLanguage }, field = "") {
  if (translated?.includes(field)) return "";
  return (field === "description" && descriptionLanguage) || language;
}
