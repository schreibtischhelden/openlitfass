import { EVENTS, expect, test } from './fixtures.js';

test('the about view names the site and its sources', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('navigation', { name: 'Ansicht' }).getByRole('link', { name: 'Über' }).click();

  await expect(page.getByRole('heading', { level: 1, name: 'example.events' })).toBeVisible();
  await expect(page.getByRole('heading', { level: 2, name: 'Woher die Termine kommen' })).toBeVisible();
  await expect(page.getByRole('link', { name: /Beispiel-Kulturzentrum/ })).toBeVisible();
  await expect(page.getByRole('link', { name: 'Termin melden' })).toHaveAttribute('href', /^mailto:/);
  await expect(page.getByRole('heading', { level: 3, name: EVENTS.market })).toBeHidden();
});

test('the subscribe dialog opens and Escape closes it', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('button', { name: 'Filter', exact: true }).click();
  await page.getByRole('button', { name: 'Termine abonnieren' }).click();

  const dialog = page.getByRole('dialog', { name: 'Kalender abonnieren' });
  await expect(dialog).toBeVisible();
  await expect(dialog.getByRole('link', { name: 'In Kalender-App öffnen' })).toHaveAttribute('href', /^webcal:/);

  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
});
