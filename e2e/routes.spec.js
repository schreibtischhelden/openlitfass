// The addresses of the app: a path per view, and after "#" what it shows.
import { at, card, cardHeading, EVENTS, EVENTS_PATH, expect, language, other, pathOf, t, test } from './fixtures.js';

const DAY_MS = 24 * 60 * 60 * 1000;
const day = (offset) => new Date(Date.parse(process.env.E2E_DATE) + offset * DAY_MS).toISOString().slice(0, 10);
const title = (page, name) => page.getByRole('heading', { level: 1, name });
const navigation = (page) => page.getByRole('navigation', { name: t('backend.nav.label') });
const entry = (page, key) => navigation(page).getByRole('link', { name: t(key) });

for (const hash of ['%', '%E0']) {
  test(`the address #${hash} shows the list without an error`, async ({ page }) => {
    const errors = [];
    page.on('console', (message) => { if (message.type() === 'error') errors.push(message.text()); });
    await page.goto(`${EVENTS_PATH}#${hash}`);

    await expect(cardHeading(page, EVENTS.market)).toBeVisible();
    expect(errors, 'errors in the console').toEqual([]);
  });
}

test('the app changes the address without loading a page, back and forward follow', async ({ page }) => {
  await page.goto(EVENTS_PATH);
  await expect(card(page, EVENTS.market)).toBeVisible();
  await page.evaluate(() => { window.isSamePage = true; });

  await entry(page, 'place.heading').click();
  await expect(page).toHaveURL(at('places'));
  await expect(page).toHaveTitle(new RegExp(`^${t('place.heading')} – `));
  await page.locator('.place-card', { hasText: 'Marktplatz' }).click();
  await expect(page).toHaveURL(at('places', 'marktplatz'));
  await entry(page, 'list.savedHeading').click();
  await expect(page).toHaveURL(at('saved'));
  await expect(entry(page, 'list.savedHeading')).toHaveAttribute('aria-current', 'page');

  await page.goBack();
  await expect(title(page, 'Marktplatz')).toBeVisible();
  await page.goBack();
  await expect(title(page, t('place.heading'))).toBeVisible();
  await page.goBack();
  await expect(card(page, EVENTS.market)).toBeVisible();
  await expect(page).toHaveURL(EVENTS_PATH);
  await page.goForward();
  await expect(title(page, t('place.heading'))).toBeVisible();
  expect(await page.evaluate(() => window.isSamePage)).toBe(true);
});

test('the period is part of the path and survives a reload', async ({ page }) => {
  await page.goto(at('weekend'));
  await expect(page.getByRole('radio', { name: t('period.weekend') })).toBeChecked();
  await expect(page).toHaveTitle(new RegExp(`^${t('period.weekend')} – `));

  await page.getByRole('radio', { name: t('period.label'), exact: true }).check();
  await expect(page).toHaveURL(new RegExp(`${pathOf('period')}#`));
  await page.reload();
  await expect(page.getByRole('radio', { name: t('period.label'), exact: true })).toBeChecked();
});

test('an event goes back to the period it was opened from', async ({ page }) => {
  await page.goto(at('events', day(1)));
  await card(page, EVENTS.tomorrow).click();
  await expect(title(page, EVENTS.tomorrow)).toBeVisible();
  await page.getByRole('button', { name: t('event.back'), exact: true }).click();

  await expect(page).toHaveURL(at('events', day(1)));
  await expect(card(page, EVENTS.tomorrow)).toBeVisible();
});

test('a link opens in a new tab with the keys of the browser', async ({ page, context }) => {
  await page.goto(EVENTS_PATH);
  await expect(card(page, EVENTS.market)).toBeVisible();
  const opened = context.waitForEvent('page');
  await entry(page, 'place.heading').click({ modifiers: ['ControlOrMeta'] });

  await expect(await opened).toHaveURL(at('places'));
  await expect(page).toHaveURL(EVENTS_PATH);
});

// Every address that worked up to v0.16.0-rc.4, on a site with one language
// at "/" and the other one below its directory.
test.describe('a former address leads to its view', () => {
  for (const [hash, address] of [
    [`tag/${day(1)}`, at('events', day(1))],
    [`woche/${day(0)}`, at('period', day(0))],
    [`zeitraum/${day(0)}/3`, at('period', `${day(0)}/3`)],
    ['gemerkt', at('saved')], ['ueber', at('about')], ['einstellungen', at('settings')], ['orte', at('places')],
    ['ort/marktplatz', at('places', 'marktplatz')],
    ['inbox-pflanzentausch', at('events', 'inbox-pflanzentausch')],
  ]) {
    test(`/#${hash.replace(/\d{4}-\d{2}-\d{2}/, 'day')}`, async ({ page }) => {
      await page.goto(`/#${hash}`);
      await expect(page).toHaveURL(address);
      await expect(page.getByRole('heading', { level: 1 }).first()).toBeAttached();
    });
  }

  test(`/${other}/#gemerkt stays in its language`, async ({ page }) => {
    await page.goto(`/${other}/#gemerkt`);
    await expect(page).toHaveURL(pathOf('saved', other));
    await expect(page.locator('html')).toHaveAttribute('lang', other);
  });

  test('the search of a static page keeps its text', async ({ page }) => {
    await page.goto('/?suche=Sommerfest');
    await expect(cardHeading(page, EVENTS.festival)).toBeVisible();
    await expect(page).toHaveURL(EVENTS_PATH);
  });

  for (const [former, path] of [
    ['termine/', pathOf('events')], ['termine/sommerfest-e2e.html', `${EVENTS_PATH}sommerfest-e2e.html`],
    ['orte/', pathOf('places')], ['orte/marktplatz.html', `${pathOf('places')}marktplatz.html`],
    [`${other}/termine/`, pathOf('events', other)], [`${other}/orte/marktplatz.html`, `${pathOf('places', other)}marktplatz.html`],
    [`${language}/termine/sommerfest-e2e.html`, `${EVENTS_PATH}sommerfest-e2e.html`],
  ]) {
    test(`/${former}`, async ({ request }) => {
      const response = await request.get(`/${former}`);
      expect(response.status()).toBe(200);
      expect(new URL(response.url()).pathname).toBe(path);
    });
  }
});

test('the default language with its code leads to the address without, with query and hash', async ({ page }) => {
  await page.goto(`/${language}/weekend/?a=1#${day(9)}`);
  await expect(page).toHaveURL(new RegExp(`//[^/]+${pathOf('weekend')}\\?a=1#`));
  await expect(page.locator('html')).toHaveAttribute('lang', language);
});

test('"Alle Orte" leads to the places after a detour over an event', async ({ page }) => {
  await page.goto(at('places'));
  await page.locator('.place-card', { hasText: 'Marktplatz' }).click();
  await entry(page, 'list.heading').click();
  await card(page, EVENTS.market).click();
  await page.locator('#viewDetail').getByRole('link', { name: 'Marktplatz' }).click();

  await page.getByRole('button', { name: t('place.all') }).click();
  await expect(title(page, t('place.heading'))).toBeVisible();
  await expect(page).toHaveURL(at('places'));
});
