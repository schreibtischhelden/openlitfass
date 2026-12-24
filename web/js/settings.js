/* openLitfass – old name of device-settings.js
   Instance pages written by the config UI (site/impressum.html, …) load
   js/settings.js as a classic script. It has to keep working for them:
   applies the chosen colour scheme and moves old entries. */
import("./device-settings.js").catch((err) => console.warn("settings:", err));
