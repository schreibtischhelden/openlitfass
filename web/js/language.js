/* openLitfass – sends a visitor who prefers another language there
   Only the pages of the default language load it, and only on a site with
   several languages (build-site). The page names its language and the address
   of each other version, so no path words are needed here:
     <script src="js/language.js" data-language="de" data-versions="en=en/">
   A classic script before the stylesheets, so that nothing is painted before a
   redirect. A choice stored on the device wins over the browser's languages;
   crawlers stay, so that the default language stays visible to them. */
(() => {
  const script = /** @type {HTMLScriptElement} */ (document.currentScript);
  if (/bot|crawl|spider|slurp|lighthouse|facebookexternalhit/i.test(navigator.userAgent)) return;
  const own = script.dataset.language || "";
  const versions = new Map((script.dataset.versions || "").split(" ")
    .map((entry) => /** @type {[string, string]} */ (entry.split("="))));
  const offered = (/** @type {string} */ code) => code === own || versions.has(code);

  let choice = "";
  try {
    choice = String(JSON.parse(localStorage.getItem("openlitfass:settings") || "{}").language || "");
  } catch { /* storage blocked or broken: the browser's languages decide */ }
  if (!offered(choice)) {
    const languages = navigator.languages?.length ? navigator.languages : [navigator.language || ""];
    choice = languages.map((tag) => tag.toLowerCase().split("-")[0]).find(offered) || own;
  }

  const target = versions.get(choice);
  if (target) location.replace(target + location.search + location.hash);
})();
