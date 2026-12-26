// What the app says when there is nothing to show: what is the case, what
// helps, one action. Without the service worker, which would answer the
// requests that these tests change (its copies: offline.spec.js).
import { at, cardHeading, EVENTS, EVENTS_PATH, expect, t, test } from './fixtures.js';

test.use({ serviceWorkers: 'block' });

const DAY_MS = 24 * 60 * 60 * 1000;
const day = (offset) => new Date(Date.parse(process.env.E2E_DATE) + offset * DAY_MS).toISOString().slice(0, 10);
const message = (page) => page.locator('.empty-state:visible');
const title = (page) => message(page).locator('.empty-state__title');
const hint = (page) => message(page).locator('.empty-state__hint');
const action = (page, name) => message(page).getByRole('button', { name, exact: true });
const link = (page, name) => message(page).getByRole('link', { name, exact: true });
const category = (page, name) => page.getByRole('group', { name: t('backend.filter.categories') }).getByRole('button', { name, exact: true });
const search = (page) => page.locator('#searchInput');
const status = (page) => page.locator('#resultCount');

async function chooseCategory(page, name) {
  // Rare categories are folded away.
  if (!await category(page, name).isVisible()) await page.getByRole('button', { name: t('filter.more') }).click();
  await category(page, name).click();
}

test.describe('the list', () => {
  test('a day without events leads to the next day that has some', async ({ page }) => {
    await page.goto(at('events', day(50)));

    await expect(title(page)).toHaveText(t('list.emptyRange'));
    await expect(hint(page)).toContainText(t('list.nextDay', { day: '' }).trim());
    await expect(status(page)).toContainText(t('list.emptyRange'));
    await action(page, t('list.showNext')).click();

    await expect(cardHeading(page, EVENTS.festival)).toBeVisible();
    await expect(message(page)).toHaveCount(0);
  });

  test('a day after the last event leads back to today', async ({ page }) => {
    await page.goto(at('events', day(200)));

    await expect(hint(page)).toHaveText(t('list.emptyLateHint'));
    await expect(page.locator('#backToToday')).toHaveCount(0);
    await action(page, t('list.showToday')).click();

    await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  });

  test('a period without matching events names the filters', async ({ page }) => {
    await page.goto(EVENTS_PATH);
    await expect(cardHeading(page, EVENTS.market)).toBeVisible();
    await chooseCategory(page, 'Natur');

    await expect(title(page)).toHaveText(t('list.emptyRangeFiltered', { filters: 'Natur' }));
    await action(page, t('list.showNext')).click();

    await expect(cardHeading(page, EVENTS.tomorrow)).toBeVisible();
  });

  test('filters without any match are named and can be reset', async ({ page }) => {
    await page.goto(EVENTS_PATH);
    await expect(cardHeading(page, EVENTS.market)).toBeVisible();
    await chooseCategory(page, 'Beratung');
    await page.getByRole('group', { name: t('backend.filter.attributes') }).getByRole('button', { name: t('attribute.free') }).click();

    await expect(title(page)).toHaveText(t('list.emptyFiltered', { filters: `Beratung, ${t('attribute.free')}` }));
    await action(page, t('filter.reset')).click();

    await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  });

  test('no events at all', async ({ page }) => {
    await page.route('**/data/events.json', (route) => route.fulfill({ json: { events: [] } }));
    await page.goto(EVENTS_PATH);

    await expect(title(page)).toHaveText(t('list.emptyNoData'));
    await page.unroute('**/data/events.json');
    await action(page, t('list.checkAgain')).click();

    await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  });
});

test.describe('the search', () => {
  test('names the term and can be cleared', async ({ page }) => {
    await page.goto(EVENTS_PATH);
    await search(page).fill('gibtesnicht');

    await expect(title(page)).toHaveText(t('search.empty', { query: 'gibtesnicht' }));
    await action(page, t('search.clear')).click();

    await expect(cardHeading(page, EVENTS.market)).toBeVisible();
    await expect(search(page)).toHaveValue('');
  });

  test('leads to the places that match, and back', async ({ page }) => {
    await page.goto(EVENTS_PATH);
    await search(page).fill('Alte Linde');

    await expect(hint(page)).toHaveText(t('search.emptyPlacesHint', { count: 1 }));
    await action(page, t('search.showPlaces')).click();

    await expect(page.locator('#viewPlaces .place-card')).toHaveText(/Alte Linde/);
    await expect(search(page)).toHaveValue('Alte Linde');
    await expect(page.locator('#placesHeading')).toBeFocused();
    await page.goBack();
    await expect(title(page)).toHaveText(t('search.empty', { query: 'Alte Linde' }));
  });

  test('says when only the filters hide the hits, and keeps the term', async ({ page }) => {
    await page.goto(EVENTS_PATH);
    await expect(cardHeading(page, EVENTS.market)).toBeVisible();
    await chooseCategory(page, 'Sport');
    await search(page).fill('Flohmarkt');

    await expect(title(page)).toHaveText(t('search.emptyFiltered', { query: 'Flohmarkt', filters: 'Sport' }));
    await expect(hint(page)).toHaveText(t('search.emptyFilteredHint', { count: 1 }));
    await action(page, t('filter.reset')).click();

    await expect(cardHeading(page, EVENTS.market)).toBeVisible();
    await expect(search(page)).toHaveValue('Flohmarkt');
  });

  test('is announced once per search, not with every key', async ({ page }) => {
    await page.goto(EVENTS_PATH);
    await expect(cardHeading(page, EVENTS.market)).toBeVisible();
    await page.evaluate(() => {
      window.announced = 0;
      new MutationObserver(() => { window.announced += 1; }).observe(document.getElementById('resultCount'), { childList: true });
    });
    await search(page).pressSequentially('xyzxyz');

    await expect(status(page)).toHaveText(`${t('search.empty', { query: 'xyzxyz' })} · ${t('search.allDays')}`);
    expect(await page.evaluate(() => window.announced)).toBeLessThan(4);
  });

  test('of the places names the type as well', async ({ page }) => {
    await page.goto(at('places'));
    await page.locator('[data-place-type="Garten"]').click();
    await search(page).fill('Linde');

    await expect(title(page)).toHaveText(t('place.noneFoundOfType', { type: 'Garten', term: 'Linde' }));
    await expect(page.locator('#placeCount')).toHaveText(t('place.noneFoundOfType', { type: 'Garten', term: 'Linde' }));
    await action(page, t('place.showAll')).click();

    await expect(page.locator('#viewPlaces .place-card')).toHaveCount(3);
  });
});

test.describe('saved events', () => {
  test('none yet: how to save one, and the way to the events', async ({ page }) => {
    await page.goto(at('saved'));

    await expect(title(page)).toHaveText(t('list.emptySaved'));
    await expect(hint(page)).toHaveText(t('list.emptySavedHint'));
    await link(page, t('list.showEvents')).click();

    await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  });

  test('all of them over', async ({ page }) => {
    await page.addInitScript(() => localStorage.setItem('openlitfass:saved:/', '["laengst-vorbei"]'));
    await page.goto(at('saved'));

    await expect(title(page)).toHaveText(t('list.emptySavedPast'));
  });
});

test('a place without events leads to the events', async ({ page }) => {
  await page.goto(at('places', 'alte-linde'));

  await expect(title(page)).toHaveText(t('place.noUpcoming'));
  await link(page, t('list.showEvents')).click();

  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
});

test.describe('an address that leads to nothing', () => {
  for (const { name, address, text, way, to } of [
    { name: 'an event', address: at('events', 'laengst-vorbei'), text: 'missing.event', way: 'list.showEvents', to: '#listHeading' },
    { name: 'a place', address: at('places', 'weg'), text: 'missing.place', way: 'place.showAll', to: '#placesHeading' },
  ]) {
    test(`${name} that is gone says so and leads on`, async ({ page }) => {
      await page.goto(address);

      await expect(page.getByRole('heading', { level: 1, name: t(text) })).toBeVisible();
      await expect(page).toHaveTitle(new RegExp(`^${t(text)} – `));
      await expect(page.locator('#toolbar')).toBeHidden();
      await link(page, t(way)).press('Enter');

      await expect(page.locator(to)).toBeFocused();
    });
  }

  test('the focus goes to the message, the search still works', async ({ page }) => {
    await page.goto(EVENTS_PATH);
    await expect(cardHeading(page, EVENTS.market)).toBeVisible();
    await page.evaluate(() => { location.hash = 'laengst-vorbei'; });

    await expect(page.getByRole('heading', { level: 1, name: t('missing.event') })).toBeFocused();
    await search(page).fill('Flohmarkt');
    await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  });

  test('without places in the instance the places are no page', async ({ page }) => {
    await page.route('**/data/places.json', (route) => route.fulfill({ status: 404, body: '' }));
    await page.goto(at('places'));

    await expect(page.getByRole('heading', { level: 1, name: t('missing.page') })).toBeVisible();
  });
});

test.describe('data that does not load', () => {
  test('the message comes above prerendered events, and trying again helps', async ({ page }) => {
    await page.route('**/data/events.json', (route) => route.abort());
    await page.goto(EVENTS_PATH);

    await expect(title(page)).toHaveText(t('common.loadError'));
    await expect(status(page)).toHaveText(t('common.loadError'));
    await expect(message(page)).toBeInViewport();
    await expect(page.locator('#toolbar')).toBeHidden();
    await page.unroute('**/data/events.json');
    await action(page, t('common.retry')).click();

    await expect(cardHeading(page, EVENTS.market)).toBeVisible();
    await expect(message(page)).toHaveCount(0);
  });

  test('broken data', async ({ page }) => {
    await page.route('**/data/events.json', (route) => route.fulfill({ body: '<html>' }));
    await page.goto(EVENTS_PATH);

    await expect(title(page)).toHaveText(t('common.loadError'));
    await expect(hint(page)).toHaveText(t('common.loadErrorHint'));
  });

  test('a device without a network', async ({ page }) => {
    await page.addInitScript(() => Object.defineProperty(navigator, 'onLine', { value: false }));
    await page.route('**/data/*.json', (route) => route.abort());
    await page.goto(EVENTS_PATH);

    await expect(hint(page)).toHaveText(t('common.loadErrorOffline'));
  });

  test('places that failed are not taken for missing', async ({ page }) => {
    await page.route('**/data/places.json', (route) => route.fulfill({ status: 503, body: '' }));
    await page.goto(EVENTS_PATH);
    await page.locator('#navPlaces').click();

    await expect(page.getByRole('heading', { level: 1, name: t('place.loadError') })).toBeVisible();
    await page.unroute('**/data/places.json');
    await action(page, t('common.retry')).click();

    await expect(page.locator('#viewPlaces .place-card')).toHaveCount(3);
  });

  test('a long wait on a page without prerendered events is named', async ({ page }) => {
    await page.route('**/', async (route) => {
      const response = await route.fetch();
      const body = (await response.text()).replace(/(<div id="eventGroups">)[\s\S]*?(<\/div>\s*<div class="empty-state" id="emptyState")/, '$1$2');
      await route.fulfill({ response, body });
    });
    let release;
    const released = new Promise((resolve) => { release = resolve; });
    await page.route('**/data/events.json', async (route) => { await released; await route.continue(); });
    await page.goto(EVENTS_PATH, { waitUntil: 'commit' });

    await expect(title(page)).toHaveText(t('list.loading'));
    release();
    await expect(cardHeading(page, EVENTS.market)).toBeVisible();
    await expect(message(page)).toHaveCount(0);
  });
});
