import { expect, test } from './fixtures.js';

test('the focused date picker has a visible outline', async ({ page }) => {
  await page.goto('/');
  const label = page.locator('.date-label');
  await expect(label).toHaveCSS('outline-style', 'none');

  await page.getByLabel('Datum wählen').focus();
  await expect(label).toHaveCSS('outline-style', 'solid');
});

test('a search without matches is announced', async ({ page }) => {
  await page.goto('/');
  const status = page.locator('#resultCount');
  await expect(status).toHaveText('2 Termine');

  await page.getByRole('button', { name: 'Suche öffnen' }).click();
  await page.getByRole('combobox', { name: 'Events durchsuchen' }).fill('gibtesnicht');

  // In the accessibility tree, but out of sight: the message below is what shows.
  await expect(page.getByRole('status').filter({ hasText: 'Termine' })).toHaveText('0 Termine');
  await expect(status).toHaveClass(/sr-only/);
  await expect(status).toHaveCSS('width', '1px');
});
