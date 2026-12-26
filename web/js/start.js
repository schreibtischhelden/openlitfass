/* openLitfass – leads from "/" and "/<language>/" to the app
   (build-site, redirects.go):
     <script src="js/start.js" data-versions="en= de=de/">
   The languages to choose from with their directories, the default one first.
   The choice is that of js/language.js, made here so that a visitor is led on
   only once.

   Until v0.16.0 the app was here, with its view after the "#". Links from then
   have German words in every language, and they lead to the same view as before.
   A bare id is still in use: fetch gives it to an event without a link of its
   own, as the one address that fits every language. */
(() => {
  const script = /** @type {HTMLScriptElement} */ (document.currentScript);
  const versions = new Map((script.dataset.versions || "").split(" ")
    .map((entry) => /** @type {[string, string]} */ (entry.split("="))));
  const [language] = versions.keys();
  const offered = (/** @type {string} */ code) => versions.has(code);

  function chosenLanguage() {
    if (/bot|crawl|spider|slurp|lighthouse|facebookexternalhit/i.test(navigator.userAgent)) return language;
    try {
      const choice = String(JSON.parse(localStorage.getItem("openlitfass:settings") || "{}").language || "");
      if (offered(choice)) return choice;
    } catch { /* storage blocked or broken: the browser's languages decide */ }
    const languages = navigator.languages?.length ? navigator.languages : [navigator.language || ""];
    return languages.map((tag) => tag.toLowerCase().split("-")[0]).find(offered) || language;
  }

  /** @type {Record<string, string>} */
  const formerViews = { gemerkt: "saved", ueber: "about", einstellungen: "settings", orte: "places" };
  /** @type {[RegExp, string][]} */
  const formerRoutes = [
    [/^tag\/([\d-]+)$/, "events"], [/^wochenende\/([\d-]+)$/, "weekend"], [/^woche\/([\d-]+)$/, "period"],
    [/^zeitraum\/([\d-]+\/\d+)$/, "period"], [/^ort\/(.+)$/, "places"]
  ];

  /**
   * @param {string} hash Without "#".
   * @returns {[string, string]} The view and what follows the "#" there.
   */
  function viewOf(hash) {
    if (Object.hasOwn(formerViews, hash)) return [formerViews[hash], ""];
    for (const [pattern, view] of formerRoutes) {
      const match = pattern.exec(hash);
      if (match) return [view, match[1]];
    }
    return ["events", hash];
  }

  const query = new URLSearchParams(location.search);
  const search = query.get("suche");
  if (search !== null) {
    query.delete("suche");
    query.set("search", search);
  }
  // As it was, unless it changes: a query can be more than names and values.
  const params = search === null ? location.search : `?${query}`;
  const [view, rest] = viewOf(location.hash.slice(1));
  location.replace(`${versions.get(chosenLanguage()) || ""}${view}/${params}${rest && `#${rest}`}`);
})();
