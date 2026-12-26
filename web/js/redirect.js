/* openLitfass – leads from another address to the one in use
   (build-site, redirects.go), keeping the query and the part after "#":
     <script src="../js/redirect.js" data-to="../events/x.html"> */
(() => {
  const script = /** @type {HTMLScriptElement} */ (document.currentScript);
  location.replace((script.dataset.to || "./") + location.search + location.hash);
})();
