// The list of places: cards, order, search, type filter and overview map.
import { at, EVENTS_PATH, expect, t, test } from './fixtures.js';

const names = (page) => page.locator('.place-card h3');
const field = (page) => page.getByRole('combobox', { name: t('search.placesLabel') });
const heading = (page, count) => page.getByRole('heading', { level: 1, name: `${t('place.heading')} (${count})` });

test('a card has its facts in a fixed order, a missing one leaves its line out', async ({ page }) => {
  await page.goto(at('places'));
  await expect(names(page)).toHaveText(['Marktplatz', 'Alte Linde', 'Gemeinschaftsgarten']);
  const lines = (name) => page.locator('.place-card', { has: page.getByRole('heading', { name }) }).locator('.place-card__line');
  await expect(lines('Marktplatz')).toHaveText([
    'Musterstraße 40, 99999 Musterstadt', t('hours.openTodayFrom', { time: '10:00' }), t('place.upcomingCount', { count: 2 })
  ]);
  await expect(lines('Alte Linde')).toHaveCount(0);
  await expect(lines('Gemeinschaftsgarten')).toHaveText([
    'Musterstraße 30, 99999 Musterstadt', t('hours.closedToday'), t('place.upcomingCount', { count: 1 })
  ]);
  await expect(heading(page, 3)).toBeVisible();
  await expect(page.locator('#placeCount')).toHaveText(t('place.count', { count: 3 }));
});

test('the opening hours follow the clock', async ({ page }) => {
  await page.goto(at('places'));
  const hours = page.locator('.place-card', { hasText: 'Musterstraße 40' }).locator('.place-card__line').nth(1);
  await expect(hours).toHaveText(t('hours.openTodayFrom', { time: '10:00' }));
  await page.clock.setFixedTime(new Date(`${process.env.E2E_DATE}T11:00:00Z`));
  await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
  await expect(hours).toHaveText(t('hours.openTodayUntil', { time: '18:00' }));
});

test('the search field searches the places and keeps the search of the events apart', async ({ page }) => {
  await page.goto(at('places'));
  await field(page).fill('musterstraße 30');
  await expect(names(page)).toHaveText(['Gemeinschaftsgarten']);
  await expect(heading(page, 1)).toBeVisible();
  await expect(page).toHaveURL(at('places'));
  await expect(page.getByRole('listbox')).toBeHidden();

  await page.getByRole('link', { name: t('list.heading'), exact: true }).click();
  const events = page.getByRole('combobox', { name: t('backend.search.label') });
  await expect(events).toHaveValue('');
  await page.getByRole('link', { name: t('place.heading'), exact: true }).click();
  await expect(field(page)).toHaveValue('musterstraße 30');
  await expect(names(page)).toHaveText(['Gemeinschaftsgarten']);

  await page.getByRole('button', { name: t('search.clear') }).click();
  await expect(names(page)).toHaveCount(3);
  await expect(field(page)).toBeFocused();
});

test('on a phone closing the search field shows all places again', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 700 });
  await page.goto(at('places'));
  const lens = page.getByRole('button', { name: t('backend.search.open') });
  await lens.click();
  await field(page).fill('musterstraße 30');
  await expect(names(page)).toHaveCount(1);
  await lens.click();
  await expect(field(page)).toBeHidden();
  await expect(names(page)).toHaveCount(3);
});

test('typing on the page of a place leads to the list of places and keeps the focus', async ({ page }) => {
  await page.goto(at('places', 'marktplatz'));
  await expect(page.getByRole('heading', { level: 1, name: 'Marktplatz' })).toBeVisible();
  await field(page).pressSequentially('linde');
  await expect(page).toHaveURL(at('places'));
  await expect(names(page)).toHaveText(['Alte Linde']);
  await expect(field(page)).toBeFocused();
  await expect(field(page)).toHaveValue('linde');
});

test('a search without matches names the term and leads back to all places', async ({ page }) => {
  await page.goto(at('places'));
  await page.getByRole('button', { name: 'Garten', exact: true }).click();
  await expect(names(page)).toHaveText(['Gemeinschaftsgarten']);
  await field(page).fill('Linde');
  await expect(page.locator('#placeGroups .empty-state').getByText(t('place.noneFoundOfType', { type: 'Garten', term: 'Linde' }))).toBeVisible();
  await expect(page.locator('#placeCount')).toHaveText(t('place.noneFoundOfType', { type: 'Garten', term: 'Linde' }));

  await page.getByRole('button', { name: t('place.showAll'), exact: true }).press('Enter');
  await expect(names(page)).toHaveCount(3);
  await expect(page.getByRole('button', { name: t('place.all'), exact: true })).toBeFocused();
});

for (const [width, columns] of [[320, 1], [768, 2], [1280, 3]]) {
  test(`${columns} columns at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 800 });
    await page.goto(at('places'));
    const list = page.locator('.place-list').first();
    await expect(list).toBeVisible();
    expect(await list.evaluate((e) => getComputedStyle(e).gridTemplateColumns.split(' ').length)).toBe(columns);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  });
}

test.describe('with a position', () => {
  test.use({ geolocation: { latitude: 51.171, longitude: 10.52 }, permissions: ['geolocation'] });

  test('the nearest place comes first, the list of events stays as it is', async ({ page }) => {
    await page.goto(at('places'));
    const button = page.getByRole('button', { name: t('near.sort') });
    await button.click();
    await expect(names(page)).toHaveText(['Alte Linde', 'Marktplatz', 'Gemeinschaftsgarten']);
    await expect(button).toHaveAttribute('aria-pressed', 'true');
    await expect(page.locator('#placeNearHint')).toHaveText(t('near.privacy'));
    await expect(page.locator('.place-card__line').first()).toHaveText(t('distance.metres', { value: 100 }));

    await button.click();
    await expect(names(page).first()).toHaveText('Marktplatz');
    await page.goto(EVENTS_PATH);
    await expect(page.locator('.active-filter')).toHaveCount(0);
  });
});

test.describe('overview map', () => {
  // Requests that pass the service worker do not always reach the route below.
  test.use({ serviceWorkers: 'block' });

  test('the overview map asks for tiles only after the click and shows the places of the list', async ({ page, context }) => {
    const requests = [];
    await context.route('https://tile.openstreetmap.org/**', (route) => {
      requests.push(route.request().url());
      return route.abort();
    });
    await page.goto(at('places'));
    const button = page.getByRole('button', { name: t('map.loadPlaces') });
    await expect(button).toBeVisible();
    expect(requests).toEqual([]);

    await button.press('Enter');
    const map = page.getByRole('application', { name: t('map.placesLabel', { count: 2 }) });
    await expect(map).toBeFocused();
    await expect.poll(() => requests.length).toBeGreaterThan(0);
    const points = map.locator('.places-map__point');
    await expect(points).toHaveCount(2);
    // Every point lies on the section, also after the window has become narrow.
    for (const width of [1280, 320]) {
      await page.setViewportSize({ width, height: 800 });
      await expect.poll(async () => {
        const frame = await map.boundingBox();
        const boxes = await Promise.all((await points.all()).map((point) => point.boundingBox()));
        return boxes.every((box) => box.x > frame.x && box.y > frame.y &&
          box.x + box.width < frame.x + frame.width && box.y + box.height < frame.y + frame.height);
      }).toBe(true);
    }

    await page.getByRole('button', { name: 'Garten', exact: true }).click();
    await expect(points.filter({ visible: true })).toHaveCount(0);

    // Back from a place the map is there again.
    await page.getByRole('button', { name: t('place.all'), exact: true }).click();
    await page.locator('.place-card').first().click();
    // The chip in the list has the same name as the way back.
    await expect(page.getByRole('heading', { level: 1, name: 'Marktplatz' })).toBeVisible();
    await page.getByRole('button', { name: t('place.all'), exact: true }).click();
    await expect(map).toBeVisible();
  });
});

test('a place is on the map when fetch found its address', async ({ page }) => {
  await page.goto(at('places', 'marktplatz'));
  await expect(page.locator('.map-snippet:visible')).toHaveAttribute('data-lat', '51.16');

  await page.goto(at('places', 'gemeinschaftsgarten'));
  await expect(page.getByRole('heading', { level: 1, name: 'Gemeinschaftsgarten' })).toBeVisible();
  await expect(page.locator('.map-snippet:visible')).toHaveCount(0);
});
