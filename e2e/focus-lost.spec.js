// A control that goes away through its own use hands the keyboard focus on
// (WCAG 2.4.3), one case per control, always with the keyboard.
import { at, card, EVENTS, EVENTS_PATH, expect, t, test } from './fixtures.js';

const button = (page, name) => page.getByRole('button', { name, exact: true });
const chip = (page, group, name) => page.getByRole('group', { name: group }).getByRole('button', { name, exact: true });
const today = (page) => page.getByRole('heading', { level: 2, name: new RegExp(`^${t('date.today')} · `) });
const tomorrow = (page) => page.getByRole('heading', { level: 2, name: new RegExp(`^${t('date.tomorrow')} · `) });
const tomorrowDate = () => new Date(Date.parse(process.env.E2E_DATE) + 24 * 60 * 60 * 1000).toISOString().slice(0, 10);

// Playwright focuses the element before it presses the key.
const activate = (locator) => locator.press('Enter');

test('"zurück zu heute" in the list goes on at the heading of today', async ({ page }) => {
  await page.goto(at('events', tomorrowDate()));
  await activate(page.locator('#backToToday'));
  await expect(today(page)).toBeFocused();
});

for (const name of [t('period.backToToday'), t('period.earlier')]) {
  test(`"${name}" in the toolbar goes on at "Später" when it ends at today`, async ({ page }) => {
    await page.goto(at('events', tomorrowDate()));
    const control = page.locator('#dateNav').getByRole('button', { name });
    await activate(control);
    await expect(control).toBeDisabled();
    await expect(button(page, t('period.later'))).toBeFocused();
  });
}

test('"Nächster Termin" in the empty list goes on at the heading of that day', async ({ page }) => {
  await page.goto(EVENTS_PATH);
  await activate(chip(page, t('backend.filter.categories'), 'Natur'));
  await activate(page.locator('#emptyNext'));
  await expect(tomorrow(page)).toBeFocused();
});

test('"Suche leeren" in the empty list goes on at the heading of today', async ({ page }) => {
  await page.goto(EVENTS_PATH);
  await page.getByRole('combobox', { name: t('backend.search.label') }).fill('gibtesnicht');
  await activate(page.locator('#emptySearch'));
  await expect(today(page)).toBeFocused();
});

test('"Zurücksetzen" of the filters goes on at the first choice', async ({ page }) => {
  await page.goto(EVENTS_PATH);
  await activate(chip(page, t('backend.filter.categories'), 'Markt'));
  await activate(chip(page, t('backend.filter.attributes'), t('attribute.free')));
  await activate(button(page, t('common.reset')));
  await expect(button(page, t('common.reset'))).toBeHidden();
  await expect(page.locator('#filterPanel button').first()).toBeFocused();
});

test('removing a chosen filter goes on at the next one, then at the list', async ({ page }) => {
  await page.goto(EVENTS_PATH);
  await activate(chip(page, t('backend.filter.categories'), 'Markt'));
  await activate(chip(page, t('backend.filter.categories'), 'Sport'));
  const chosen = page.getByRole('group', { name: t('filter.active') }).getByRole('button');
  await expect(chosen).toHaveCount(2);

  await activate(chosen.first());
  await expect(chosen).toHaveCount(1);
  await expect(chosen.first()).toBeFocused();
  await activate(chosen.first());
  await expect(chosen).toHaveCount(0);
  await expect(today(page)).toBeFocused();
});

test('an arrow key on an event goes on at the heading of the next day', async ({ page }) => {
  await page.goto(EVENTS_PATH);
  await card(page, EVENTS.market).press('ArrowRight');
  await expect(tomorrow(page)).toBeFocused();
});

test('the time status keeps the focus on the heading of a day', async ({ page }) => {
  await page.goto(EVENTS_PATH);
  await page.getByRole('radio', { name: t('period.label') }).check();
  await tomorrow(page).evaluate((h2) => { h2.tabIndex = -1; h2.focus(); });
  // After midnight in Berlin everything is drawn again; "Morgen" is then "Heute".
  await page.clock.setFixedTime(new Date(`${process.env.E2E_DATE}T23:30:00Z`));
  await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
  await expect(today(page)).toBeFocused();
});

test.describe('location', () => {
  test.use({ geolocation: { latitude: 51.13, longitude: 10.47 } });

  test.beforeEach(async ({ context }) => {
    await context.grantPermissions(['geolocation']);
  });

  test('"Entfernung aus" goes on at the list', async ({ page }) => {
    await page.goto(EVENTS_PATH);
    await activate(button(page, t('near.radius', { km: 3 })));
    await activate(page.locator('#nearOff'));
    await expect(today(page)).toBeFocused();
  });

  test('"Zurücksetzen" also forgets the location', async ({ page }) => {
    await page.goto(EVENTS_PATH);
    await activate(button(page, t('near.sort')));
    await activate(button(page, t('common.reset')));
    await expect(button(page, t('near.sort'))).toHaveAttribute('aria-pressed', 'false');
    await expect(button(page, t('common.reset'))).toBeHidden();
  });

  for (const [name, isFound] of [['found', true], ['refused', false]]) {
    test(`a radius keeps the focus while the position is ${name}`, async ({ page }) => {
      // Holds the answer of the browser until the test gives it.
      await page.addInitScript((found) => {
        navigator.geolocation.getCurrentPosition = (ok, fail) => {
          window.answer = () => (found ? ok({ coords: { latitude: 51.13, longitude: 10.47 } }) : fail({ code: 1 }));
        };
      }, isFound);
      await page.goto(EVENTS_PATH);
      const radius = button(page, t('near.radius', { km: 3 }));
      await activate(radius);
      await expect(radius).toHaveAttribute('aria-disabled', 'true');
      await expect(radius).toBeFocused();

      await page.evaluate(() => window.answer());
      await expect(radius).toHaveAttribute('aria-disabled', 'false');
      await expect(radius).toHaveAttribute('aria-pressed', String(isFound));
      await expect(radius).toBeFocused();
    });
  }
});

test.describe('maps and images', () => {
  // The service worker would answer before the routes below.
  test.use({ serviceWorkers: 'block' });
  const svg = (size) => ({ contentType: 'image/svg+xml', body: `<svg xmlns="http://www.w3.org/2000/svg" width="${size}" height="${size}"/>` });

  test.beforeEach(async ({ page }) => {
    await page.route('**/data/events.json', async (route) => {
      const response = await route.fetch();
      const data = await response.json();
      for (const event of data.events) {
        Object.assign(event.location, { lat: 51.13, lng: 10.47 });
        event.image = 'https://images.example/event.svg';
      }
      await route.fulfill({ response, json: data });
    });
    await page.route('https://tile.openstreetmap.org/**', (route) => route.fulfill(svg(256)));
  });

  async function openMarket(page) {
    await page.goto(EVENTS_PATH);
    await activate(card(page, EVENTS.market));
  }

  test('the map takes over the focus of its button', async ({ page }) => {
    await openMarket(page);
    await activate(button(page, t('map.load')));
    await expect(page.getByRole('application', { name: new RegExp(`^${t('map.label')}`) })).toBeFocused();
  });

  test('the image takes over the focus of its button', async ({ page }) => {
    await page.route('https://images.example/**', (route) => route.fulfill(svg(10)));
    await openMarket(page);
    await activate(page.getByRole('button', { name: t('image.load', { host: 'images.example' }) }));
    await expect(page.getByRole('img', { name: t('image.alt', { title: EVENTS.market }) })).toBeFocused();
  });

  test('an image that cannot be loaded leaves the focus at the heading', async ({ page }) => {
    await page.route('https://images.example/**', (route) => route.fulfill({ status: 404, body: '' }));
    await openMarket(page);
    await activate(page.getByRole('button', { name: t('image.load', { host: 'images.example' }) }));
    await expect(page.locator('.event-image')).toBeHidden();
    await expect(page.getByRole('heading', { level: 1, name: EVENTS.market })).toBeFocused();
  });
});
