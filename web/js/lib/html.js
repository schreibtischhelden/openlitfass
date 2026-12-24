/* openLitfass – HTML and URL helpers
   Pure functions without a DOM of their own. Texts and URLs come from feeds
   of other sites: all markup is written with the html tag, which escapes
   every value, and reaches the page through setHtml or appendHtml. There is
   deliberately no way to declare a string as markup. */

/** @type {Record<string, string>} */
const ENTITIES = { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" };

const escapeHtml = (/** @type {unknown} */ text) => String(text).replace(/[&<>"']/g, (c) => ENTITIES[c]);

// Finished markup. The class is not exported, and html recognises it by its
// prototype, which JSON data cannot have: no value from a feed passes as markup.
class Markup {
  #text;

  /** @param {string} text */
  constructor(text) { this.#text = text; }

  toString() { return this.#text; }
}

/** @typedef {Markup} Html Result of the html tag. */

/**
 * @param {unknown} value
 * @returns {string}
 */
function valueHtml(value) {
  if (value === null || value === undefined) return "";
  if (value instanceof Markup) return value.toString();
  return Array.isArray(value) ? value.map(valueHtml).join("") : escapeHtml(value);
}

/**
 * Template tag for markup. Values are escaped; results of the tag go in as
 * they are, arrays item by item without a separator, null and undefined as
 * nothing. Everything else becomes text, also false ("aria-pressed").
 *
 * Escaping protects element content and quoted attribute values only. An
 * unquoted attribute throws; tag names, attribute names, script and style
 * elements must not contain data. A link from data also needs safeUrl.
 *
 * @param {TemplateStringsArray} strings
 * @param {...unknown} values
 * @returns {Html}
 */
export function html(strings, ...values) {
  let text = strings[0];
  values.forEach((value, i) => {
    if (strings[i].endsWith("=")) throw new TypeError(`Attribute without quotes: ${strings[i].slice(-40)}`);
    text += valueHtml(value) + strings[i + 1];
  });
  return new Markup(text);
}


/**
 * Puts markup into the {placeholders} of a text; the text is escaped.
 *
 * @param {string} text
 * @param {Record<string, unknown>} values Treated like values of the html tag.
 * @returns {Html}
 */
export function fillHtml(text, values) {
  const parts = text.split(/\{(\w+)\}/g);
  return html`${parts.map((part, i) => (i % 2 === 0 ? part : Object.hasOwn(values, part) ? values[part] : `{${part}}`))}`;
}

/**
 * Joins values with a separator. Without one an array in html does.
 *
 * @param {unknown[]} parts Treated like values of the html tag.
 * @param {string} separator
 * @returns {Html}
 */
export function joinHtml(parts, separator) {
  return html`${parts.map((part, i) => (i ? [separator, part] : part))}`;
}

/** @param {unknown} markup */
function markupOnly(markup) {
  if (!(markup instanceof Markup)) throw new TypeError("Not a result of the html tag");
  return markup.toString();
}

/**
 * Replaces the content of an element.
 *
 * @param {Element} element
 * @param {Html} markup Anything else throws.
 */
export function setHtml(element, markup) { element.innerHTML = markupOnly(markup); }

/**
 * Adds markup at the end of an element.
 *
 * @param {Element} element
 * @param {Html} markup Anything else throws.
 */
export function appendHtml(element, markup) { element.insertAdjacentHTML("beforeend", markupOnly(markup)); }

/**
 * Reads another page of the site, to take elements from it with importNode.
 * Its scripts do not run. Never for text from elsewhere.
 *
 * @param {string} url Relative, on this site.
 * @returns {Promise<Document>}
 */
export async function loadPage(url) {
  const response = await fetch(url);
  if (!response.ok) throw new Error(`${url}: ${response.status}`);
  return new DOMParser().parseFromString(await response.text(), "text/html");
}

const SAFE_PROTOCOLS = new Set(["http:", "https:", "mailto:"]);
// Only to resolve relative links; the result is never used.
const ANY_BASE = "https://base.invalid/";

// Not URL.canParse: Safari has it since version 17 only.
/**
 * @param {string} text
 * @param {string} [base]
 */
function parseUrl(text, base) {
  try { return new URL(text, base); } catch { return null; }
}

/**
 * Lets only http(s), mailto and relative links through: a "javascript:" link
 * from a feed would be executable code. Links with user information
 * ("https://a@b/") and links that name another host without a scheme
 * ("//host") are rejected, too.
 *
 * @param {unknown} url
 * @returns {string} The trimmed link, or "#".
 */
export function safeUrl(url) {
  const text = String(url || "").trim();
  const parsed = parseUrl(text, ANY_BASE);
  if (!parsed || !SAFE_PROTOCOLS.has(parsed.protocol) || parsed.username || parsed.password) return "#";
  const isRelative = !parseUrl(text);
  if (isRelative && parsed.origin !== new URL(ANY_BASE).origin) return "#";
  return text;
}

/**
 * @param {string} url
 * @param {string} base Address of the page.
 * @returns {boolean} Does the link leave the site?
 */
export function isExternal(url, base) {
  const target = parseUrl(url, base);
  return target !== null && target.origin !== new URL(base).origin;
}

const TRAILING_PUNCTUATION = ".,;:!?)]";

/**
 * Turns the http(s) addresses in a text into links. Punctuation at the end
 * does not belong to the address.
 *
 * @param {unknown} text
 * @param {(url: string) => Html} link Returns the markup for an address.
 * @returns {Html}
 */
export function linkify(text, link) {
  const parts = String(text).split(/(https?:\/\/[^\s<>"]+)/g);
  return html`${parts.map((part, i) => {
    if (i % 2 === 0) return part;
    let end = part.length;
    while (TRAILING_PUNCTUATION.includes(part[end - 1])) end--;
    return [link(part.slice(0, end)), part.slice(end)];
  })}`;
}

/**
 * Marks the first occurrence of the query in a label.
 *
 * @param {string} label
 * @param {string} query
 * @returns {Html}
 */
export function highlight(label, query) {
  const wanted = query.trim().toLowerCase();
  const start = wanted ? label.toLowerCase().indexOf(wanted) : -1;
  if (start < 0) return html`${label}`;
  const end = start + wanted.length;
  return html`${label.slice(0, start)}<mark>${label.slice(start, end)}</mark>${label.slice(end)}`;
}
