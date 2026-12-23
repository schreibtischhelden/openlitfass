import { expect, test } from './fixtures.js';

test('the arrow keys go through the suggestions and wrap', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('button', { name: 'Suche öffnen' }).click();
  const search = page.getByRole('combobox', { name: 'Events durchsuchen' });
  await search.fill('markt');
  const options = page.getByRole('listbox', { name: 'Suchvorschläge' }).getByRole('option');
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
