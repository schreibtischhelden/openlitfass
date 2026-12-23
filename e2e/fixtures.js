// Shared setup of all specs: the browser clock stands still on the first day
// of the prepared instance, and an uncaught error on any page fails the test,
// as does anything the Content-Security-Policy blocks.
import { test as base, expect } from '@playwright/test';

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
};

export const card = (page, title) => page.getByRole('link', { name: title });
export const cardHeading = (page, title) => page.getByRole('heading', { level: 3, name: title });
