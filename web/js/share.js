/* openLitfass – Teilen auf den statischen Termin- und Ortsseiten
   (templates/event.html, place.html): Web Share API, sonst Link kopieren.
   Ohne JavaScript bleibt der Knopf verborgen. Geteilt wird die Adresse
   dieser Seite. */
(function () {
  var b = document.getElementById("staticShare");
  if (!b || !(navigator.share || navigator.clipboard)) return;
  var c = document.querySelector("link[rel=canonical]");
  var url = c ? c.href : location.href;
  b.hidden = false;
  b.addEventListener("click", function () {
    if (navigator.share) {
      // Rejects when the visitor closes the share sheet; nothing to report.
      navigator.share({ title: document.title, url: url }).catch(function () {});
    } else {
      navigator.clipboard.writeText(url).then(
        function () { b.textContent = "Link kopiert"; },
        function () { b.textContent = "Kopieren nicht möglich"; }
      );
    }
  });
})();
