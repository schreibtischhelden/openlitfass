import { card, cardHeading, EVENTS, expect, test } from './fixtures.js';

test('an event opens in the detail view and "Zurück" returns to the list', async ({ page }) => {
  await page.goto('/');
  await card(page, EVENTS.market).click();

  await expect(page.getByRole('heading', { level: 1, name: EVENTS.market })).toBeVisible();
  await expect(page.getByText('10:00 – 16:00 Uhr')).toBeVisible();
  await expect(page.getByRole('link', { name: /Zur Veranstaltung/ })).toHaveAttribute('href', 'https://example.org/flohmarkt');
  await expect(cardHeading(page, EVENTS.sport)).toBeHidden();

  await page.getByRole('button', { name: 'Zurück', exact: true }).click();

  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  await expect(cardHeading(page, EVENTS.sport)).toBeVisible();
  await expect(page.getByRole('heading', { level: 1, name: EVENTS.market })).toBeHidden();
});
