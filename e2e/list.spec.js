import { card, cardHeading, EVENTS, expect, test, t } from './fixtures.js';

test.beforeEach(async ({ page }) => {
  await page.goto('/');
});

test('shows today with its events', async ({ page }) => {
  await expect(page.getByRole('heading', { level: 2, name: new RegExp(`^${t('date.today')} · `) })).toBeVisible();
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  await expect(cardHeading(page, EVENTS.sport)).toBeVisible();
  await expect(cardHeading(page, EVENTS.past)).toBeHidden();
  await expect(cardHeading(page, EVENTS.tomorrow)).toBeHidden();
  await expect(page.getByRole('status').filter({ hasText: t('list.heading') })).toHaveText(t('list.eventCount', { count: 2 }));
});

test('a category filter narrows the list', async ({ page }) => {
  await page.getByRole('button', { name: t('filter.label'), exact: true }).click();
  const chip = page.getByRole('group', { name: t('backend.filter.categories') }).getByRole('button', { name: 'Markt', exact: true });
  await chip.click();

  await expect(chip).toHaveAttribute('aria-pressed', 'true');
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  await expect(cardHeading(page, EVENTS.sport)).toBeHidden();

  await page.getByRole('button', { name: `Markt – ${t('common.remove')}` }).click();
  await expect(cardHeading(page, EVENTS.sport)).toBeVisible();
});

test('the text search offers suggestions and narrows the list', async ({ page }) => {
  await page.getByRole('button', { name: t('backend.search.open') }).click();
  const search = page.getByRole('combobox', { name: t('backend.search.label') });
  await expect(search).toBeFocused();
  await search.fill('flohm');

  const suggestion = page.getByRole('listbox', { name: t('backend.search.suggestions') }).getByRole('option', { name: EVENTS.market });
  await expect(suggestion).toBeVisible();
  await expect(card(page, EVENTS.market)).toBeVisible();
  await expect(card(page, EVENTS.sport)).toBeHidden();

  await search.press('ArrowDown');
  await search.press('Enter');
  await expect(search).toHaveValue(EVENTS.market);
  await expect(page.getByRole('listbox', { name: t('backend.search.suggestions') })).toBeHidden();
  await expect(card(page, EVENTS.market)).toBeVisible();
});

test('the search finds events on later days', async ({ page }) => {
  await page.getByRole('button', { name: t('backend.search.open') }).click();
  await page.getByRole('combobox', { name: t('backend.search.label') }).fill('pflanzentausch');

  await expect(cardHeading(page, EVENTS.tomorrow)).toBeVisible();
  await expect(cardHeading(page, EVENTS.market)).toBeHidden();
});

test('closing the search brings the toolbar back to today', async ({ page }) => {
  await page.goto('/');
  const later = page.getByRole('button', { name: t('period.later') });
  await page.getByRole('button', { name: t('backend.search.open') }).click();
  await page.getByRole('combobox', { name: t('backend.search.label') }).fill('pflanzentausch');
  // Only now has the delayed redraw run.
  await expect(cardHeading(page, EVENTS.tomorrow)).toBeVisible();
  await expect(later).toBeDisabled();

  await page.locator('#searchToggle').click();
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  await expect(later).toBeEnabled();
  await expect(page.locator('#dateText')).not.toHaveText(t('period.allDates'));
});
