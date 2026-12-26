import { at, card, cardHeading, EVENTS, EVENTS_PATH, expect, t, test } from './fixtures.js';

test('an event opens in the detail view and "Zurück" returns to the list', async ({ page }) => {
  await page.goto(EVENTS_PATH);
  await card(page, EVENTS.market).click();

  await expect(page.getByRole('heading', { level: 1, name: EVENTS.market })).toBeVisible();
  await expect(page.getByText(t('time.range', { start: '10:00', end: '16:00' }))).toBeVisible();
  await expect(page.getByRole('link', { name: new RegExp(t('event.toOrganiser')) })).toHaveAttribute('href', 'https://api.musterstadt.example/flohmarkt');
  await expect(cardHeading(page, EVENTS.sport)).toBeHidden();

  await page.getByRole('button', { name: t('event.back'), exact: true }).click();

  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  await expect(cardHeading(page, EVENTS.sport)).toBeVisible();
  await expect(page.getByRole('heading', { level: 1, name: EVENTS.market })).toBeHidden();
});

const TILES = 'https://tile.openstreetmap.org/**';
const mapButton = (page) => page.getByRole('button', { name: t('map.load') });
const routeLink = (page) => page.getByRole('link', { name: t('map.route') });
const fact = (page, label) => page.locator('#viewDetail .fact-list > div').filter({ has: page.getByRole('term').filter({ hasText: label }) }).getByRole('definition');

test.describe('map', () => {
  // The service worker would answer before the route below.
  test.use({ serviceWorkers: 'block' });

  test('the route appears only together with the opened map', async ({ page }) => {
    let tiles = 0;
    await page.route(TILES, (route) => { tiles++; return route.abort(); });
    await page.goto(EVENTS_PATH);
    await card(page, EVENTS.market).click();
    await expect(mapButton(page)).toBeVisible();
    await expect(routeLink(page)).toHaveCount(0);
    expect(tiles, 'tiles before the click').toBe(0);

    await mapButton(page).click();

    await expect(page.locator('#viewDetail .map-snippet__map')).toBeFocused();
    await expect(routeLink(page)).toHaveAttribute('href', 'https://www.openstreetmap.org/directions?to=51.16%2C10.45#map=17/51.16/10.45');
    await expect.poll(() => tiles).toBeGreaterThan(0);
  });
});

test('an event without coordinates has neither map nor route', async ({ page }) => {
  await page.goto(at('events', 'inbox-pflanzentausch'));

  await expect(page.getByRole('heading', { level: 1, name: EVENTS.tomorrow })).toBeVisible();
  await expect(fact(page, t('fact.place')).getByRole('link')).toHaveAttribute('href', '../places/#gemeinschaftsgarten');
  await expect(mapButton(page)).toHaveCount(0);
  await expect(routeLink(page)).toHaveCount(0);
});

test('price and registration have their own lines, an unknown price has none', async ({ page }) => {
  await page.goto(at('events', 'beispiel-wcs-1a2b3c4d5e'));
  await expect(fact(page, t('fact.price'))).toContainText('3');
  await expect(fact(page, t('fact.registration'))).toHaveText(t('fact.registrationNeeded'));

  await page.goto(at('events', 'beispiel-json-a7b8c9d0e1'));
  await expect(page.getByRole('heading', { level: 1, name: 'Vogelbeobachtung im Park' })).toBeVisible();
  await expect(fact(page, t('fact.registration'))).toHaveText(t('fact.registrationNeeded'));
  await expect(fact(page, t('fact.price'))).toHaveCount(0);
});
