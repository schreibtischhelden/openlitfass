import { cardHeading, EVENTS, expect, test } from './fixtures.js';

test('a starred event shows under "Gemerkt" and survives a reload', async ({ page }) => {
  await page.goto('/');
  const star = page.getByRole('button', { name: `Merken: ${EVENTS.market}` });
  await star.click();
  await expect(page.getByRole('button', { name: `Nicht mehr merken: ${EVENTS.market}` })).toHaveAttribute('aria-pressed', 'true');

  await page.getByRole('navigation', { name: 'Ansicht' }).getByRole('link', { name: /Gemerkt/ }).click();
  await expect(page.getByRole('status').filter({ hasText: 'Gemerkt' })).toHaveText('Gemerkt · 1 Termin');
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  await expect(cardHeading(page, EVENTS.sport)).toBeHidden();

  await page.reload();
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  await expect(page.getByRole('button', { name: `Nicht mehr merken: ${EVENTS.market}` })).toBeVisible();
});
