/* openLitfass – gewähltes Farbschema vor dem ersten Zeichnen setzen (kein
   Aufblitzen). Wird ohne defer im <head> geladen, eine eigene Datei statt
   Inline-Skript wegen der Content-Security-Policy (#109). Ohne Wahl gilt
   die Systemeinstellung (prefers-color-scheme). Liest openlitfass:settings
   (js/device-settings.js), bis zum ersten Laden von device-settings.js auch noch den
   alten Schlüssel openlitfass:theme. */
try{var s=JSON.parse(localStorage.getItem("openlitfass:settings")||"{}"),t=s&&s.theme||localStorage.getItem("openlitfass:theme");if(t==="dark"||t==="light")document.documentElement.setAttribute("data-theme",t)}catch(e){}
