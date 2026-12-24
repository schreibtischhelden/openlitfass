import { expect, test, t } from './fixtures.js';

test('the arrow keys go through the suggestions and wrap', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('button', { name: t('backend.search.open') }).click();
  const search = page.getByRole('combobox', { name: t('backend.search.label') });
  await search.fill('markt');
  const options = page.getByRole('listbox', { name: t('backend.search.suggestions') }).getByRole('option');
  await expect(options.nth(2)).toBeVisible();
  const selected = (option) => expect(option).toHaveAttribute('aria-selected', 'true');

  await search.press('ArrowUp');
  await selected(options.last());
  await search.press('ArrowDown');
  await selected(options.first());
  await search.press('ArrowUp');
  await selected(options.last());

  await search.fill('mark');
  await search.press('ArrowDown');
  await selected(options.first());
});
