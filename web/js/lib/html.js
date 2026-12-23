/* openLitfass – HTML and URL helpers
   Pure functions without DOM. Texts and URLs come from feeds of other sites:
   everything that goes into markup passes through here. */

/** @type {Record<string, string>} */
const ENTITIES = { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" };

/**
 * Escapes text for element content and quoted attributes.
 *
 * @param {unknown} text
 * @returns {string}
 */
export function escapeHtml(text) {
  return String(text).replace(/[&<>"']/g, (c) => ENTITIES[c]);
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
 * Escapes text and turns the http(s) addresses in it into links. Punctuation
 * at the end does not belong to the address.
 *
 * @param {unknown} text
 * @param {(url: string) => string} link Returns the markup for an address.
 * @returns {string}
 */
export function linkify(text, link) {
  return String(text).split(/(https?:\/\/[^\s<>"]+)/g).map((part, i) => {
    if (i % 2 === 0) return escapeHtml(part);
    let end = part.length;
    while (TRAILING_PUNCTUATION.includes(part[end - 1])) end--;
    return link(part.slice(0, end)) + escapeHtml(part.slice(end));
  }).join("");
}

/**
 * Escapes a label and marks the first occurrence of the query.
 *
 * @param {string} label
 * @param {string} query
 * @returns {string}
 */
export function highlight(label, query) {
  const wanted = query.trim().toLowerCase();
  const start = wanted ? label.toLowerCase().indexOf(wanted) : -1;
  if (start < 0) return escapeHtml(label);
  const end = start + wanted.length;
  return `${escapeHtml(label.slice(0, start))}<mark>${escapeHtml(label.slice(start, end))}</mark>${escapeHtml(label.slice(end))}`;
}
