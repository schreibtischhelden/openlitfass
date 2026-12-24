import { cardHeading, EVENTS, expect, test } from './fixtures.js';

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
