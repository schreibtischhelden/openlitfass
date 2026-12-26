// The Content-Security-Policy blocks inline styles on the pages openLitfass
// builds, and allows them on pages the instance brings itself. Not with the
// shared fixtures: there a blocked style fails the test.
import { expect, test } from '@playwright/test';
import { EMBED_PATH, EVENTS_PATH } from './fixtures.js';

const COLOUR = 'rgb(1, 2, 3)';

for (const path of [EVENTS_PATH, `${EVENTS_PATH}${process.env.E2E_DATE.slice(0, 7)}/`, EMBED_PATH]) {
  test(`${path} ignores inline styles`, async ({ page }) => {
    await page.goto(path);
    const colour = await page.evaluate((value) => {
      document.body.insertAdjacentHTML('beforeend', `<p id="probe" style="color:${value}">x</p>`);
      return getComputedStyle(document.getElementById('probe')).color;
    }, COLOUR);
    expect(colour).not.toBe(COLOUR);
  });
}

test('a page of the instance keeps its inline styles', async ({ page }) => {
  await page.goto('/hinweis.html');
  await expect(page.getByText('Hinweis')).toHaveCSS('color', COLOUR);
});
