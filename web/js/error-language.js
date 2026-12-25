/* openLitfass – the error page in the language of the address
   Static hosting such as GitHub Pages answers every unknown address with
   404.html in the root, which is in the default language. For an address below
   another language this leads to the error page there; serve sends that one
   itself. Only on a site with several languages (build-site):
     <script src="/js/error-language.js" data-base="/" data-languages="en fr"> */
(() => {
  const { base = "/", languages = "" } = /** @type {HTMLScriptElement} */ (document.currentScript).dataset;
  if (!location.pathname.startsWith(base)) return;
  const [code, ...rest] = location.pathname.slice(base.length).split("/");
  // Never from the error page to itself, should it be missing.
  if (!languages.split(" ").includes(code) || rest.join("/") === "404.html") return;
  location.replace(`${base}${code}/404.html`);
})();
