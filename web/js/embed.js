/* openLitfass – einbettbare Terminliste (embed.html)
   Filter und Aussehen kommen aus den URL-Parametern der einbettenden Seite:
     kategorie=Musik   (mehrfach möglich; eine Gruppe schließt ihre Mitglieder ein)
     ort=<id>          (Ort aus places.json oder Teil des Ortsnamens)
     tage=14           (nur die nächsten n Tage)
     anzahl=10         (höchstens n Termine)
     design=hell|dunkel|auto
     akzent=%23B4532A  (Akzentfarbe, #rgb oder #rrggbb)
   Die Höhe meldet die Seite per postMessage an die einbettende Seite
   ({type: "openlitfass:height", height}), damit diese das iframe anpassen
   kann.
   Mit Kalender-Feeds zeigt der Fuß einen Abo-Link: zum Feed der einen
   gefilterten Kategorie oder des einen Orts, sonst zu allen Terminen.
   Es wird nichts gespeichert und nichts nachgeladen. */
(function () {
  "use strict";

  const params = new URLSearchParams(location.search);
  const root = document.documentElement;

  const design = params.get("design");
  if (design === "hell") root.setAttribute("data-theme", "light");
  else if (design === "dunkel") root.setAttribute("data-theme", "dark");

  const accent = (params.get("akzent") || "").trim().replace(/^#?/, "#");
  if (/^#([0-9a-f]{3}|[0-9a-f]{6})$/i.test(accent)) root.style.setProperty("--color-accent-500", accent);

  function positive(name) {
    const n = parseInt(params.get(name), 10);
    return n > 0 ? n : 0;
  }

  function isoDate(d) {
    const pad = (n) => String(n).padStart(2, "0");
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
  }

  function filter() {
    const cats = params.getAll("kategorie").map((c) => c.trim().toLowerCase()).filter(Boolean);
    const place = (params.get("ort") || "").trim().toLowerCase();
    const days = positive("tage");
    const limit = positive("anzahl");
    const now = new Date();
    const today = isoDate(now);
    const until = days ? isoDate(new Date(now.getFullYear(), now.getMonth(), now.getDate() + days)) : "";
    let shown = 0;
    document.querySelectorAll(".day-group").forEach((day) => {
      const date = day.dataset.date;
      let inDay = 0;
      day.querySelectorAll("li").forEach((li) => {
        const ok = date >= today && (!until || date < until) &&
          (!cats.length || li.dataset.kategorie.toLowerCase().split("|").some((c) => cats.includes(c))) &&
          (!place || li.dataset.ort.toLowerCase() === place || li.dataset.ortname.toLowerCase().includes(place)) &&
          (!limit || shown < limit);
        li.hidden = !ok;
        if (ok) { shown++; inDay++; }
      });
      day.hidden = inDay === 0;
    });
    document.getElementById("embedEmpty").hidden = shown > 0;
  }

  function subscribeLink() {
    const link = document.getElementById("embedSubscribe");
    if (!link) return;
    const cats = params.getAll("kategorie").map((c) => c.trim().toLowerCase()).filter(Boolean);
    const place = (params.get("ort") || "").trim().toLowerCase();
    let path = "";
    if (cats.length === 1 && !place) {
      let byName = {};
      try { byName = JSON.parse(link.dataset.kategorien || "{}"); } catch (e) { /* kein Feed je Kategorie */ }
      path = Object.prototype.hasOwnProperty.call(byName, cats[0]) ? byName[cats[0]] : "";
    } else if (place && !cats.length && link.dataset.orte) {
      // Nur eine Orts-ID hat einen Feed, ein Teil des Namens nicht.
      const li = [...document.querySelectorAll("li[data-ort]")].find((el) => el.dataset.ort.toLowerCase() === place);
      if (li && /^[A-Za-z0-9][A-Za-z0-9_-]{0,150}$/.test(li.dataset.ort)) path = link.dataset.orte + li.dataset.ort + ".ics";
    }
    if (path) link.textContent = "Diese Termine abonnieren";
    else path = link.getAttribute("href");
    link.href = new URL(path, location.href).href.replace(/^https?:/i, "webcal:");
  }

  // Gemessen wird der Inhalt (body), nicht das Dokument: scrollHeight ist
  // nie kleiner als das iframe selbst, eine einmal zu groß gemeldete Höhe
  // bliebe sonst stehen.
  let reported = 0;
  function reportHeight() {
    if (window.parent === window) return;
    const height = Math.ceil(document.body.getBoundingClientRect().height);
    if (height === reported) return;
    reported = height;
    // Nur die Höhe, keine Inhalte: daher darf jede einbettende Seite sie lesen.
    window.parent.postMessage({ type: "openlitfass:height", height }, "*");
  }

  filter();
  subscribeLink();
  reportHeight();
  if ("ResizeObserver" in window) new ResizeObserver(reportHeight).observe(document.body);
  else window.addEventListener("resize", reportHeight);
})();
