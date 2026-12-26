// Shared setup of all specs: the browser clock stands still on the first day
// of the prepared instance, and an uncaught error on any page fails the test,
// as does anything the Content-Security-Policy blocks. The suite runs once per
// interface language (E2E_LANGUAGE), so the specs take interface texts from
// the catalogues with t(); content of the instance stays as it is.
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { test as base, expect } from '@playwright/test';

export const language = process.env.E2E_LANGUAGE || 'de';
const catalogue = (code) => JSON.parse(readFileSync(join(import.meta.dirname, '..', 'web', 'locales', `${code}.json`), 'utf8'));
const texts = catalogue(language);

export const other = language === 'de' ? 'en' : 'de';

// The path of a view (events, weekend, period, places, saved, about, settings).
// Only the pages of the other language are below a directory of theirs.
export const pathOf = (view, code = language) => `${code === language ? '' : `/${code}`}/${view}/`;

// The address of a view with what follows the "#": a day, an event or a place.
export const at = (view, hash = '') => pathOf(view) + (hash && `#${hash}`);

// The app, and next to it the static event pages.
export const EVENTS_PATH = pathOf('events');
export const EMBED_PATH = '/embed.html';

// The text of a key, like t() of the app; a count chooses the plural form.
export function t(key, params = {}) {
  const form = typeof params.count === 'number' ? `${key}.${new Intl.PluralRules(language).select(params.count)}` : key;
  const text = texts[form] ?? texts[key];
  if (text === undefined) throw new Error(`no text for ${key} in ${language}.json`);
  return text.replace(/\{(\w+)\}/g, (placeholder, name) => String(params[name] ?? placeholder));
}

const date = process.env.E2E_DATE;
if (!date) throw new Error('E2E_DATE is not set: run the suite with scripts/check.sh e2e');

// 08:00 or 09:00 in Berlin: before the first event of the day.
const now = new Date(`${date}T07:00:00Z`);

export const test = base.extend({
  page: async ({ page }, use) => {
    const errors = [];
    page.on('pageerror', (error) => errors.push(error.message));
    await page.exposeFunction('reportViolation', (text) => errors.push(text));
    await page.addInitScript(() => {
      document.addEventListener('securitypolicyviolation', (e) => {
        window.reportViolation(`blocked by ${e.effectiveDirective}: ${e.blockedURI} ${e.sample} (${location.pathname})`);
      });
    });
    await page.clock.setFixedTime(now);
    await use(page);
    expect(errors, 'uncaught errors on the page').toEqual([]);
  },
});

export { expect };

// Events of the example instance, named after their day relative to E2E_DATE.
export const EVENTS = {
  past: 'Lesung: Geschichten aus dem Kiez',
  market: 'Flohmarkt am Marktplatz',
  sport: 'Eltern-Kind-Turnen',
  tomorrow: 'Pflanzentausch im Gemeinschaftsgarten',
  festival: 'Sommerfest im Park',
};

// Only the cards of the app: until it has started, the page shows prerendered
// ones that lead to the static pages.
export const card = (page, title) => page.getByRole('link', { name: title }).and(page.locator('[href*="/#"]'));
export const cardHeading = (page, title) => page.getByRole('heading', { level: 3, name: title });
