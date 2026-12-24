/* openLitfass – paths of the calendar files (.ics)
   build-site writes the files (kalender/, backend/internal/site/feeds.go) and
   lists them in data/site.json under "feeds". Without events there are none. */

/** @typedef {{ all: string, events?: string, places?: string, categories?: Record<string, string> }} Feeds */

const FEED_ID = /^[A-Za-z0-9][A-Za-z0-9_-]{0,150}$/;

/**
 * @param {string | undefined} dir
 * @param {string | undefined} id
 */
function icsPath(dir, id) {
  return dir && FEED_ID.test(id || "") ? `${dir}${id}.ics` : "";
}

/**
 * @param {Feeds | null | undefined} feeds
 * @param {string} id Event id.
 * @returns {string} "" when there is no file.
 */
export function eventIcsPath(feeds, id) { return icsPath(feeds?.events, id); }

/**
 * @param {Feeds | null | undefined} feeds
 * @param {string} id Place id.
 * @returns {string} "" when there is no feed.
 */
export function placeFeedPath(feeds, id) { return icsPath(feeds?.places, id); }

/**
 * Feeds to offer for the chosen categories: with exactly one category its
 * feed first, then all events.
 *
 * @param {Feeds | null | undefined} feeds
 * @param {Set<string>} categories
 * @param {string} allLabel Label for the feed with all events.
 * @returns {{ label: string, path: string }[]}
 */
export function subscribeOptions(feeds, categories, allLabel) {
  if (!feeds) return [];
  const options = [{ label: allLabel, path: feeds.all }];
  const [name] = categories;
  if (categories.size === 1 && feeds.categories && Object.hasOwn(feeds.categories, name)) {
    options.unshift({ label: name, path: feeds.categories[name] });
  }
  return options;
}
