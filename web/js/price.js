/* openLitfass – Preisangabe eines Termins
   Reine Funktion ohne DOM, damit sie auch außerhalb des Browsers getestet
   werden kann. Fälle wie im Back end (model.Price):
   - nichts bekannt          -> ""
   - kostenlos (bekannt)     -> freeLabel
   - ein Preis ohne Art      -> "12 €"
   - Vorverkauf/Abendkasse   -> "VVK 11,34 € · AK 15 €" (oder nur einer) */
((root, factory) => {
  const api = factory();
  if (typeof module === "object" && module.exports) module.exports = api;
  else root.openLitfassPrice = api;
})(typeof self !== "undefined" ? self : globalThis, () => {
  "use strict";

  const wholeEuro = new Intl.NumberFormat("de-DE", { style: "currency", currency: "EUR", minimumFractionDigits: 0, maximumFractionDigits: 0 });
  const euroCents = new Intl.NumberFormat("de-DE", { style: "currency", currency: "EUR", minimumFractionDigits: 2, maximumFractionDigits: 2 });

  // Same rule as the static pages (priceTextDE): whole euros without
  // decimals, otherwise always two.
  const euro = {
    format(v) {
      return Math.round(v * 100) % 100 === 0 ? wholeEuro.format(v) : euroCents.format(v);
    },
  };

  function isAmount(v) { return typeof v === "number" && Number.isFinite(v); }

  // Vorverkauf und Abendkasse gehen vor dem Preis ohne Art: das Back end
  // setzt nie beide, ältere oder fremde Daten könnten es aber.
  function priceText(price, freeLabel) {
    if (!price) return "";
    if (price.free) return freeLabel;
    const parts = [];
    if (isAmount(price.advance)) parts.push(`VVK ${euro.format(price.advance)}`);
    if (isAmount(price.door)) parts.push(`AK ${euro.format(price.door)}`);
    if (parts.length) return parts.join(" · ");
    if (isAmount(price.amount)) return euro.format(price.amount);
    return "";
  }

  return { priceText };
});
