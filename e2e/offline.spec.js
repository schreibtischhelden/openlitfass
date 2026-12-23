import { cardHeading, EVENTS, expect, test } from './fixtures.js';

async function visitOnline(page) {
  await page.goto('/');
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  // Active means installed, and installing stores the app and the data.
  await page.evaluate(async () => {
    await navigator.serviceWorker.ready;
  });
}

async function goOffline(page, context) {
  await context.setOffline(true);
  // Proves that the network is gone: /healthz is in no cache.
  await expect(page.evaluate(() => fetch('/healthz', { cache: 'no-store' }))).rejects.toThrow();
}

test('starts offline after one online visit', async ({ page, context }) => {
  await visitOnline(page);
  await goOffline(page, context);

  await page.reload();
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  await expect(cardHeading(page, EVENTS.sport)).toBeVisible();
});

test('starts offline from a link with a query', async ({ page, context }) => {
  await visitOnline(page);
  await goOffline(page, context);

  await page.goto('/?utm_source=flyer');
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  await expect(page).toHaveURL(/\?utm_source=flyer$/);
});

test('shows the older data when the connection hangs', async ({ page, context, browserName }) => {
  test.skip(browserName !== 'chromium', 'Playwright sees the requests of a service worker only in Chromium');
  await visitOnline(page);
  let hanging = 0;
  // Never answered.
  await context.route('**/data/*.json', () => { hanging += 1; });

  await page.reload();
  await expect(cardHeading(page, EVENTS.market)).toBeVisible({ timeout: 10_000 });
  expect(hanging).toBeGreaterThan(0);
});
