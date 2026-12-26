// The site under a path of a domain (baseUrl "…/calendar/"), behind a proxy
// that keeps the path: scripts/check.sh e2e serves such an instance and sets
// E2E_BASE_PATH.
import { cardHeading, EVENTS, EVENTS_PATH, expect, pathOf, t, test } from './fixtures.js';

const BASE = process.env.E2E_BASE_PATH;
const APP = `${BASE}${EVENTS_PATH.slice(1)}`;

test.skip(!BASE, 'only against the instance under a path');

// Every address of the own host that the pages ask for, to find one that
// leaves the path.
let outside;
test.beforeEach(({ context, baseURL }) => {
  outside = [];
  context.on('request', (request) => {
    const url = new URL(request.url());
    if (url.origin === new URL(baseURL).origin && !`${url.pathname}/`.startsWith(BASE)) outside.push(url.pathname);
  });
});
test.afterEach(() => {
  expect(outside, 'requests outside the path').toEqual([]);
});

test('the app and its static pages stay below the path', async ({ page }) => {
  await page.goto(BASE);
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  await page.waitForLoadState('networkidle');

  await page.goto(`${BASE}${pathOf('places').slice(1)}`);
  await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
  await page.waitForLoadState('networkidle');

  // Former addresses, too.
  await page.goto(`${BASE}#ort/marktplatz`);
  await expect(page.getByRole('heading', { level: 1, name: 'Marktplatz' })).toBeVisible();
  expect(new URL(page.url()).pathname).toBe(`${BASE}${pathOf('places').slice(1)}`);
});

test('the service worker covers the path and starts offline', async ({ page, context, browserName }) => {
  test.skip(browserName === 'firefox', 'Playwright cuts off the page in Firefox, not its service worker');
  await page.goto(BASE);
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  const { scope, caches: names } = await page.evaluate(async () => {
    const registration = await navigator.serviceWorker.ready;
    return { scope: new URL(registration.scope).pathname, caches: await caches.keys() };
  });
  expect(scope).toBe(BASE);
  expect(names.filter((name) => !name.startsWith(`openlitfass:${BASE}:`))).toEqual([]);

  await context.setOffline(true);
  await page.reload();
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
});

test('the error page of an unknown address loads its files from the path', async ({ page }) => {
  const response = await page.goto(`${BASE}no/such/page`);
  expect(response?.status()).toBe(404);
  await expect(page.getByRole('heading', { level: 1, name: t('missing.page') })).toBeVisible();
  await expect(page.getByRole('link', { name: t('list.showEvents') })).toHaveAttribute('href', APP);
  await page.waitForLoadState('networkidle');
});

test('the path without a slash leads to the start page', async ({ page }) => {
  await page.goto(BASE.slice(0, -1));
  await expect(page).toHaveURL((url) => url.pathname === APP);
});

test('the embed and the source map work below the path', async ({ page, request }) => {
  await page.goto(`${BASE}embed.html`);
  await expect(page.getByRole('link', { name: t('backend.embed.subscribeAll') })).toHaveAttribute('href', /^webcal:/);
  await page.goto(BASE);
  const script = await page.locator('script[src*="app.bundle"]').getAttribute('src');
  const map = await request.get(`${new URL(script, page.url())}.map`);
  expect(map.ok()).toBe(true);
});
