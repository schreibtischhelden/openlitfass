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

  await page.getByRole('combobox', { name: t('backend.search.label') }).fill('gibtesnicht');

  // The count is in the visible heading, the line below has the message for screen readers.
  await expect(page.getByRole('status').filter({ hasText: t('search.allDays') })).toHaveText(`${t('search.empty', { query: 'gibtesnicht' })} · ${t('search.allDays')}`);
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(t('search.hits', { count: 0, query: 'gibtesnicht' }));
  await expect(status.locator('.sr-only')).toHaveCSS('width', '1px');
  await expect(status).toBeInViewport();
});
