import { at, cardHeading, EVENTS, EVENTS_PATH, expect, t, test } from './fixtures.js';

async function visitOnline(page) {
  await page.goto(EVENTS_PATH);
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

const FIREFOX = 'Playwright cuts off the page in Firefox, not its service worker, which still gets the latest data';

test('starts offline after one online visit', async ({ page, context }) => {
  await visitOnline(page);
  await goOffline(page, context);

  await page.reload();
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  await expect(cardHeading(page, EVENTS.sport)).toBeVisible();
});

test('names an older copy in every view, until the page is loaded again', async ({ page, context, browserName }) => {
  test.skip(browserName === 'firefox', FIREFOX);
  await visitOnline(page);
  await goOffline(page, context);

  await page.reload();
  const notice = page.locator('#copyNotice');
  await expect(notice).toContainText(t('list.olderCopy').split('{when}')[0].trim());
  await page.goto(at('saved'));
  await expect(notice).toBeVisible();

  await context.setOffline(false);
  await notice.getByRole('button', { name: t('common.retry') }).click();
  await expect(page.getByText(t('list.emptySaved')).last()).toBeVisible();
  await expect(notice).toBeEmpty();
});

test('without a copy of the events the message names the cause', async ({ page, context, browserName }) => {
  test.skip(browserName === 'firefox', FIREFOX);
  await visitOnline(page);
  await page.evaluate(() => caches.delete('openlitfass-data'));
  await goOffline(page, context);

  await page.reload();
  await expect(page.locator('#emptyState')).toContainText(t('common.loadError'));
  await expect(page.locator('#emptyState').getByRole('button', { name: t('common.retry') })).toBeVisible();
});

test('starts offline from a link with a query', async ({ page, context }) => {
  await visitOnline(page);
  await goOffline(page, context);

  await page.goto('/?utm_source=flyer');
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  await expect(page).toHaveURL(/\?utm_source=flyer$/);
});

test('every view and every way in starts offline', async ({ page, context }) => {
  await visitOnline(page);
  await goOffline(page, context);

  await page.goto(at('places'));
  await expect(page.getByRole('heading', { level: 1, name: t('place.heading') })).toBeVisible();
  await page.goto(at('places', 'marktplatz'));
  await expect(page.getByRole('heading', { level: 1, name: 'Marktplatz' })).toBeVisible();
  await page.goto('/');
  await expect(page).toHaveURL(EVENTS_PATH);
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
});

test('shows the older data when the connection hangs', async ({ page, context, browserName }) => {
  test.skip(browserName !== 'chromium', 'Playwright sees the requests of a service worker only in Chromium');
  await visitOnline(page);
  let hanging = 0;
  // Never answered.
  await context.route('**/data/*.json', () => { hanging += 1; });

  await page.reload();
  await expect(cardHeading(page, EVENTS.market)).toBeVisible({ timeout: 10_000 });
  await expect(page.locator('#copyNotice')).toContainText(t('list.olderCopy').split('{when}')[0].trim());
  expect(hanging).toBeGreaterThan(0);
});
