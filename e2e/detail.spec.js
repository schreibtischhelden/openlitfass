import { card, cardHeading, EVENTS, expect, test, t } from './fixtures.js';

test('an event opens in the detail view and "Zurück" returns to the list', async ({ page }) => {
  await page.goto('/');
  await card(page, EVENTS.market).click();

  await expect(page.getByRole('heading', { level: 1, name: EVENTS.market })).toBeVisible();
  await expect(page.getByText(t('time.range', { start: '10:00', end: '16:00' }))).toBeVisible();
  await expect(page.getByRole('link', { name: new RegExp(t('event.toOrganiser')) })).toHaveAttribute('href', 'https://example.org/flohmarkt');
  await expect(cardHeading(page, EVENTS.sport)).toBeHidden();

  await page.getByRole('button', { name: t('event.back'), exact: true }).click();

  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  await expect(cardHeading(page, EVENTS.sport)).toBeVisible();
  await expect(page.getByRole('heading', { level: 1, name: EVENTS.market })).toBeHidden();
});
