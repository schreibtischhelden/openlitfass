// The embeddable list (OL_EMBED) with its "kategorie" parameter.
import { cardHeading, EVENTS, expect, test } from './fixtures.js';

test('shows every event without a parameter', async ({ page }) => {
  await page.goto('/embed.html');
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  await expect(cardHeading(page, EVENTS.sport)).toBeVisible();
  await expect(cardHeading(page, EVENTS.past)).toBeHidden();
});

test('"kategorie" filters the list and the subscribe link', async ({ page }) => {
  await page.goto('/embed.html?kategorie=Markt');
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  await expect(cardHeading(page, EVENTS.sport)).toBeHidden();
  await expect(cardHeading(page, EVENTS.tomorrow)).toBeHidden();
  await expect(page.getByRole('link', { name: 'Diese Termine abonnieren' })).toHaveAttribute('href', /^webcal:.*\.ics$/);
});
