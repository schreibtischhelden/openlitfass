/* openLitfass – Textsuche über die Termine
   Reine Funktionen ohne DOM, damit sie auch außerhalb des Browsers getestet
   werden können. Der durchsuchte Text eines Termins wird nur einmal
   aufbereitet, die Suchanfrage nur einmal je Filterlauf, die Namen für die Vorschläge
   nur einmal je Datenstand und Tag. Dazu die Verzögerung, mit der die
   Liste beim Tippen neu aufgebaut wird. */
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

  // "KINO" -> "Kino": Versalien aus Ortsnamen lesbar machen.
  function niceWord(w) {
    return w.length > 3 && w === w.toUpperCase() ? w[0] + w.slice(1).toLowerCase() : w;
  }

  // Alle Namen, die die Suche vorschlagen kann, mit Anzahl der Termine ab
  // today: Orte (samt einzelner Wörter), Typen und Titel.
  function suggestionIndex(events, today) {
    const pools = { place: new Map(), type: new Map(), name: new Map() };
    const add = (pool, label) => {
      if (!label) return;
      const key = fold(label);
      const hit = pool.get(key);
      if (hit) hit.count++;
      else pool.set(key, { key, label, count: 1 });
    };
    for (const ev of events) {
      if (ev.date < today) continue;
      const place = ev.location && ev.location.name;
      add(pools.place, place);
      if (place) {
        // Einzelwörter nur, wenn der Name aus mehreren besteht.
        const words = [...new Set(place.split(/[\s,/–-]+/).filter((w) => w.length >= 4))];
        if (words.length > 1) words.forEach((w) => add(pools.place, niceWord(w)));
      }
      add(pools.type, ev.category);
      add(pools.name, ev.title);
    }
    return { place: [...pools.place.values()], type: [...pools.type.values()], name: [...pools.name.values()] };
  }

  // Passende Vorschläge aus dem Index, ab 2 Zeichen. types legt Reihenfolge
  // und Höchstzahl je Art fest: [{ key: "place", max: 4 }, …].
  function suggest(index, query, types) {
    const q = fold(query.trim());
    if (q.length < 2) return [];
    const rank = (e) => (e.key.startsWith(q) ? 0 : e.key.includes(" " + q) ? 1 : 2);
    const out = [];
    for (const t of types) {
      index[t.key]
        .filter((e) => e.key.includes(q))
        .sort((a, b) => rank(a) - rank(b) || b.count - a.count || a.label.localeCompare(b.label, "de"))
        .slice(0, t.max)
        .forEach((e) => out.push({ type: t.key, label: e.label, count: e.count }));
    }
    return out;
  }

  // Ruft fn erst auf, wenn delay ms lang kein neues schedule() kam. cancel()
  // verwirft den wartenden Aufruf, flush() holt ihn sofort nach.
  function debounce(fn, delay) {
    let timer = null;
    function cancel() {
      clearTimeout(timer);
      timer = null;
    }
    function run() {
      cancel();
      fn();
    }
    return {
      schedule() {
        cancel();
        timer = setTimeout(run, delay);
      },
      flush() {
        if (timer !== null) run();
      },
      pending: () => timer !== null,
      cancel
    };
  }

  return { fold, matcher, suggestionIndex, suggest, debounce };
});
