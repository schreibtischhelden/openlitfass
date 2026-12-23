/* openLitfass – price of an event
   Pure functions without DOM, so they can be tested outside the browser.
   Cases as in the back end (model.Price):
   - nothing known           -> ""
   - free (known)            -> freeLabel
   - a price without a kind  -> "12 €"
   - advance sale/door       -> "VVK 11,34 € · AK 15 €" (or only one) */

const wholeEuro = new Intl.NumberFormat("de-DE", { style: "currency", currency: "EUR", minimumFractionDigits: 0, maximumFractionDigits: 0 });
const euroCents = new Intl.NumberFormat("de-DE", { style: "currency", currency: "EUR", minimumFractionDigits: 2, maximumFractionDigits: 2 });

// Same rule as the static pages (priceTextDE): whole euros without decimals,
// otherwise always two.
function euro(v) {
  return Math.round(v * 100) % 100 === 0 ? wholeEuro.format(v) : euroCents.format(v);
}

function isAmount(v) { return typeof v === "number" && Number.isFinite(v); }

/**
 * Price of an event as text. Advance sale and door price win over the price
 * without a kind: the back end never sets both, older or foreign data might.
 *
 * @param {{ free?: boolean, advance?: number, door?: number, amount?: number } | null | undefined} price
 * @param {string} freeLabel Text for a free event.
 * @returns {string} "" when nothing is known.
 */
export function priceText(price, freeLabel) {
  if (!price) return "";
  if (price.free) return freeLabel;
  const parts = [];
  if (isAmount(price.advance)) parts.push(`VVK ${euro(price.advance)}`);
  if (isAmount(price.door)) parts.push(`AK ${euro(price.door)}`);
  if (parts.length) return parts.join(" · ");
  if (isAmount(price.amount)) return euro(price.amount);
  return "";
}
