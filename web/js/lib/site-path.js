/* openLitfass – paths of the site, seen from a page of the app
   Such a page (events/, de/events/) carries the way to the site root in
   <html data-root="../../">. Data, feeds and the instance's own pages exist once,
   at the root. */

/**
 * @param {string | undefined} path From the configuration or the build.
 * @param {string} root "../../", "" at the root.
 * @returns {string | undefined} Relative paths below root, anything else as it is.
 */
export function underRoot(path, root) {
  if (!path || path.includes(":") || path.startsWith("/") || path.startsWith("#")) return path;
  return root + path;
}

/**
 * @param {SiteConfig} site data/site.json
 * @param {string} root
 * @returns {SiteConfig} With every path of the site seen from the page.
 */
export function siteUnderRoot(site, root) {
  if (!root) return site;
  const at = (/** @type {string | undefined} */ path) => underRoot(path, root);
  const { feeds } = site;
  return {
    ...site,
    imprintUrl: at(site.imprintUrl),
    privacyUrl: at(site.privacyUrl),
    submitUrl: at(site.submitUrl),
    feeds: feeds && {
      all: root + feeds.all,
      events: at(feeds.events),
      places: at(feeds.places),
      categories: feeds.categories && Object.fromEntries(
        Object.entries(feeds.categories).map(([name, path]) => [name, root + path]))
    }
  };
}
