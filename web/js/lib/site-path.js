/* openLitfass – paths of the site, seen from a page of the app
   Such a page (events/, de/events/) carries the way to the site root in
   <html data-root="../../">. Data, feeds and the instance's own pages exist once,
   at the root; a language with feeds of its own has them in its directory
   (<html data-feeds="en/">). */

/**
 * @param {SiteConfig} site data/site.json
 * @param {string} tag The language of the page.
 * @returns {SiteConfig} With the title and description of that language.
 */
export function siteInLanguage(site, tag) {
  const texts = site.translations?.[tag.split("-")[0].toLowerCase()];
  if (!texts) return site;
  return { ...site, title: texts.title || site.title, description: texts.description || site.description };
}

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
 * @param {string} [feedsDir] "en/", "" for the feeds at the root.
 * @returns {SiteConfig} With every path of the site seen from the page.
 */
export function siteUnderRoot(site, root, feedsDir = "") {
  if (!root) return site;
  const at = (/** @type {string | undefined} */ path) => underRoot(path, root);
  const { feeds } = site;
  const feedsRoot = root + feedsDir;
  const feed = (/** @type {string | undefined} */ path) => underRoot(path, feedsRoot);
  return {
    ...site,
    imprintUrl: at(site.imprintUrl),
    privacyUrl: at(site.privacyUrl),
    submitUrl: at(site.submitUrl),
    feeds: feeds && {
      all: feedsRoot + feeds.all,
      events: feed(feeds.events),
      places: feed(feeds.places),
      categories: feeds.categories && Object.fromEntries(
        Object.entries(feeds.categories).map(([name, path]) => [name, feedsRoot + path]))
    }
  };
}
