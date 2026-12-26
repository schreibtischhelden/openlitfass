// The first visit: requests, a dead connection and a stable layout. Without
// the service worker, which would answer or repeat the requests.
import { cardHeading, EMBED_PATH, EVENTS, EVENTS_PATH, expect, t, test } from './fixtures.js';

test.use({ serviceWorkers: 'block' });

test('loads the data early and nothing twice', async ({ page }) => {
  const requested = [];
  page.on('request', (request) => requested.push(new URL(request.url()).pathname));

  await page.goto(EVENTS_PATH);
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  await page.waitForLoadState('networkidle');

  expect(requested).toContain('/data/events.json');
  expect(requested.filter((path, i) => requested.indexOf(path) !== i)).toEqual([]);
});

test('loads the app as one bundle', async ({ page }) => {
  const scripts = [];
  page.on('request', (request) => {
    if (request.resourceType() === 'script') scripts.push(new URL(request.url()).pathname);
  });

  await page.goto(EVENTS_PATH);
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();

  // Each under a name with its hash, so that no cache hands out the script of
  // another build. language.js is that of a site with several languages.
  expect(scripts.filter((path) => !/\.[0-9a-f]{10}\.js$/.test(path))).toEqual([]);
  expect(scripts.map((path) => path.replace(/\.[0-9a-f]{10}\./, '.')).filter((path) => path !== '/js/language.js').sort())
    .toEqual(['/js/app.bundle.js', '/js/data.js', '/js/theme-init.js']);
});

test('no page names a script or style sheet without its hash', async ({ request }) => {
  const list = await (await request.get(EVENTS_PATH)).text();
  const eventPage = /class="event-card[^"]*" href="(?:[^"]*\/)?([^"/]+\.html)"/.exec(list)?.[1];
  expect(eventPage).toBeTruthy();

  for (const path of ['/', EVENTS_PATH, `${EVENTS_PATH}${eventPage}`, EMBED_PATH, '/404.html']) {
    const html = await (await request.get(path)).text();
    const named = [...html.matchAll(/(?:src|href)="([^"]*(?:js|css)\/[^"]*\.(?:js|css))"/g)].map((m) => m[1]);
    expect(named.length, path).toBeGreaterThan(0);
    expect(named.filter((name) => !/\.[0-9a-f]{10}\.(js|css)$/.test(name)), path).toEqual([]);
  }
});

test('requests the data without waiting for the modules', async ({ page }) => {
  // The app's bundle waits until the data has been requested: a request that started
  // only after the modules would never come.
  let requestedData;
  const dataRequested = new Promise((resolve) => { requestedData = resolve; });
  await page.route('**/data/events.json', async (route) => { requestedData(); await route.continue(); });
  await page.route('**/js/app.bundle.*.js', async (route) => { await dataRequested; await route.continue(); });

  await page.goto(EVENTS_PATH);
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
});

test('a dead connection ends in a message', async ({ page }) => {
  // The real limit is 30 s.
  await page.addInitScript(() => {
    const timeout = AbortSignal.timeout.bind(AbortSignal);
    AbortSignal.timeout = (ms) => timeout(ms / 30);
  });
  await page.route('**/data/events.json', () => {}); // never answered
  await page.goto(EVENTS_PATH, { waitUntil: 'commit' });
  await expect(page.locator('#emptyState').getByText(t('common.loadError'))).toBeVisible();
});

test('the page does not jump when the app fills the toolbar', async ({ page, browserName }) => {
  test.skip(browserName !== 'chromium', 'only Chromium reports layout shifts');
  await page.addInitScript(() => {
    window.layoutShift = 0;
    new PerformanceObserver((list) => {
      for (const entry of list.getEntries()) window.layoutShift += entry.value;
    }).observe({ type: 'layout-shift', buffered: true });
  });
  // The data arrives after the first paint, as on a slow connection.
  await page.route('**/data/*.json', async (route) => {
    await new Promise((resolve) => { setTimeout(resolve, 500); });
    await route.continue();
  });
  await page.goto(EVENTS_PATH);
  await expect(page.getByRole('button', { name: t('period.later') })).toBeVisible();
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();

  expect(await page.evaluate(() => window.layoutShift)).toBeLessThan(0.01);
});
