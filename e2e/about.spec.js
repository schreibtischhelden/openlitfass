import { EVENTS, expect, test, t } from './fixtures.js';

test('the about view names the site and its sources', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('navigation', { name: t('backend.nav.label') }).getByRole('link', { name: t('about.label') }).click();

  await expect(page.getByRole('heading', { level: 1, name: 'example.events' })).toBeVisible();
  await expect(page.getByRole('heading', { level: 2, name: t('about.sources') })).toBeVisible();
  await expect(page.getByRole('link', { name: /Beispiel-Kulturzentrum/ })).toBeVisible();
  await expect(page.getByRole('link', { name: t('about.submitButton') })).toHaveAttribute('href', /^mailto:/);
  await expect(page.getByRole('heading', { level: 3, name: EVENTS.market })).toBeHidden();
});

test('the subscribe dialog opens, and Escape closes only the dialog', async ({ page }) => {
  await page.goto('/#ort/marktplatz');
  const opener = page.getByRole('button', { name: t('subscribe.button') });
  await opener.click();

  const dialog = page.getByRole('dialog', { name: t('subscribe.title') });
  await expect(dialog).toBeVisible();
  await expect(dialog.getByRole('link', { name: t('subscribe.open') })).toHaveAttribute('href', /^webcal:/);

  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
  await expect(opener).toBeFocused();
  expect(new URL(page.url()).hash).toBe('#ort/marktplatz');
});
