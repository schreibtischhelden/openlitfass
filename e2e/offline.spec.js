import { cardHeading, EVENTS, expect, test } from './fixtures.js';

test('starts offline after one online visit', async ({ page, context }) => {
  await page.goto('/');
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  // Active means installed, and installing stores the app and the data.
  await page.evaluate(async () => {
    await navigator.serviceWorker.ready;
  });

  await context.setOffline(true);
  // Proves that the network is gone: /healthz is in no cache.
  await expect(page.evaluate(() => fetch('/healthz', { cache: 'no-store' }))).rejects.toThrow();

  await page.reload();
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  await expect(cardHeading(page, EVENTS.sport)).toBeVisible();
});
