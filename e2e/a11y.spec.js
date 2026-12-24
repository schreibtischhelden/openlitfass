import { expect, test, t } from './fixtures.js';

test('the focused date picker has a visible outline', async ({ page }) => {
  await page.goto('/');
  const label = page.locator('.date-label');
  await expect(label).toHaveCSS('outline-style', 'none');

  await page.getByLabel(t('period.pickDate')).focus();
  await expect(label).toHaveCSS('outline-style', 'solid');
});

test('a search without matches is announced', async ({ page }) => {
  await page.goto('/');
  const status = page.locator('#resultCount');
  await expect(status).toHaveText(t('list.eventCount', { count: 2 }));

  await page.getByRole('button', { name: t('backend.search.open') }).click();
  await page.getByRole('combobox', { name: t('backend.search.label') }).fill('gibtesnicht');

  // In the accessibility tree, but out of sight: the message below is what shows.
  await expect(page.getByRole('status').filter({ hasText: t('list.heading') })).toHaveText(t('list.eventCount', { count: 0 }));
  await expect(status).toHaveClass(/sr-only/);
  await expect(status).toHaveCSS('width', '1px');
});
