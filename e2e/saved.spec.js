import { at, cardHeading, EVENTS, EVENTS_PATH, expect, t, test } from './fixtures.js';

test('a starred event shows under "Gemerkt" and survives a reload', async ({ page }) => {
  await page.goto(EVENTS_PATH);
  const star = page.getByRole('button', { name: `${t('event.save')}: ${EVENTS.market}` });
  await star.click();
  await expect(page.getByRole('button', { name: `${t('event.unsave')}: ${EVENTS.market}` })).toHaveAttribute('aria-pressed', 'true');

  await page.getByRole('navigation', { name: t('backend.nav.label') }).getByRole('link', { name: new RegExp(t('list.savedHeading')) }).click();
  await expect(page.locator('#resultCount')).toHaveText(t('list.eventCount', { count: 1 }));
  await expect(page.getByRole('heading', { level: 1, name: t('list.savedHeading') })).toBeInViewport();
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  await expect(cardHeading(page, EVENTS.sport)).toBeHidden();

  await page.reload();
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  await expect(page.getByRole('button', { name: `${t('event.unsave')}: ${EVENTS.market}` })).toBeVisible();
});

test('a list saved under the former key is still there', async ({ page, request }) => {
  const { events } = await (await request.get('/data/events.json')).json();
  const market = events.find((event) => event.title === EVENTS.market);
  const sport = events.find((event) => event.title === EVENTS.sport);
  await page.goto(EVENTS_PATH);
  // What an earlier version left after visits to "/" and "/index.html".
  await page.evaluate(([current, former]) => {
    localStorage.setItem('openlitfass:saved:/', JSON.stringify([current]));
    localStorage.setItem('openlitfass:saved:/index.html', JSON.stringify([former]));
  }, [market.id, sport.id]);

  await page.goto(at('saved'));
  await page.reload();
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  await expect(cardHeading(page, EVENTS.sport)).toBeVisible();
  expect(await page.evaluate(() => localStorage.getItem('openlitfass:saved:/index.html'))).toBeNull();
});

test('asks for persistent storage with the first saved event, not on load', async ({ page }) => {
  await page.addInitScript(() => {
    window.persistCalls = 0;
    // Not every engine has the API, and none should prompt in a test.
    Object.defineProperty(navigator, 'storage', {
      value: { persist: () => { window.persistCalls += 1; return Promise.resolve(false); } },
    });
  });
  await page.goto(EVENTS_PATH);
  const calls = () => page.evaluate(() => window.persistCalls);
  const star = page.getByRole('button', { name: `${t('event.save')}: ${EVENTS.market}` });
  await expect(star).toBeVisible();
  expect(await calls()).toBe(0);

  await star.click();
  await page.getByRole('button', { name: `${t('event.save')}: ${EVENTS.sport}` }).click();
  expect(await calls()).toBe(1);
});

test('two tabs keep one saved list', async ({ context, page }) => {
  await page.goto(at('saved'));
  const other = await context.newPage();
  await other.goto(EVENTS_PATH);

  await other.getByRole('button', { name: `${t('event.save')}: ${EVENTS.market}` }).click();
  // The first tab follows: card, star and badge.
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  await expect(page.getByRole('navigation', { name: t('backend.nav.label') }).getByRole('link', { name: new RegExp(t('list.savedHeading')) })).toContainText('1');

  await page.goto(EVENTS_PATH);
  await page.getByRole('button', { name: `${t('event.save')}: ${EVENTS.sport}` }).click();
  await expect(other.getByRole('button', { name: `${t('event.unsave')}: ${EVENTS.sport}` })).toHaveAttribute('aria-pressed', 'true');

  await page.reload();
  await expect(page.getByRole('button', { name: `${t('event.unsave')}: ${EVENTS.market}` })).toBeVisible();
  await expect(page.getByRole('button', { name: `${t('event.unsave')}: ${EVENTS.sport}` })).toBeVisible();
});
