import { cardHeading, EVENTS, expect, test, t } from './fixtures.js';

for (const hash of ['#%', '#termin/%E0']) {
  test(`the address ${hash} shows the list without an error`, async ({ page }) => {
    const errors = [];
    page.on('console', (message) => {
      // places.json is optional, the example instance has none.
      const { url } = message.location();
      if (message.type() === 'error' && !url.endsWith('/data/places.json')) errors.push(message.text());
    });
    await page.goto(`/${hash}`);

    await expect(cardHeading(page, EVENTS.market)).toBeVisible();
    expect(errors, 'errors in the console').toEqual([]);
  });
}

test('"Alle Orte" leads to the places after a detour over an event', async ({ page }) => {
  await page.goto('/#orte');
  // Not by its name: until the app starts, the page holds links to static pages.
  await page.locator('.place-card', { hasText: 'Marktplatz' }).click();
  await page.getByRole('navigation', { name: t('backend.nav.label') }).getByRole('link', { name: t('list.heading') }).click();
  await page.getByRole('link', { name: EVENTS.market }).click();
  await page.locator('#viewDetail a[href="#ort/marktplatz"]').click();

  await page.getByRole('button', { name: t('place.all') }).click();
  await expect(page.getByRole('heading', { level: 1, name: t('place.heading') })).toBeVisible();
});
