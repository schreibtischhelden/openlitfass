/* openLitfass – Textsuche über die Termine
   Reine Funktionen ohne DOM, damit sie auch außerhalb des Browsers getestet
   werden können. Der durchsuchte Text eines Termins wird nur einmal
   aufbereitet, die Suchanfrage nur einmal je Filterlauf. */
((root, factory) => {
  const api = factory();
  if (typeof module === "object" && module.exports) module.exports = api;
  else root.openLitfassSearch = api;
})(typeof self !== "undefined" ? self : globalThis, () => {
  "use strict";

  // Vergleichsform: klein, ohne Akzente, ß = ss ("Weißensee" ~ "weissensee").
  function fold(s) {
    return String(s || "").toLowerCase().normalize("NFD").replace(/[\u0300-\u036f]/g, "").replace(/ß/g, "ss");
  }

  // Neben den Terminen statt an ihnen: die Termine selbst bleiben unverändert.
  const texts = new WeakMap();
  function searchText(ev) {
    let text = texts.get(ev);
    if (text === undefined) {
      text = fold([ev.title, ev.description, ev.category, ev.organizer, ev.location && ev.location.name]
        .filter(Boolean).join(" "));
      texts.set(ev, text);
    }
    return text;
  }

  // Liefert die Prüfung für eine Suchanfrage: (ev) => kommt sie im Termin vor?
  function matcher(query) {
    const q = fold(query);
    return (ev) => searchText(ev).includes(q);
  }

  return { fold, matcher };
});
