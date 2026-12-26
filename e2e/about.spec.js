import { at, EVENTS, EVENTS_PATH, expect, t, test } from './fixtures.js';

const sources = (page) => page.locator('summary', { hasText: t('about.sourceCount', { count: 4 }) });

test('the about view names the site first and keeps its sources collapsed', async ({ page }) => {
  await page.goto(EVENTS_PATH);
  await page.getByRole('navigation', { name: t('backend.nav.label') }).getByRole('link', { name: t('about.label') }).click();

  await expect(page.getByRole('heading', { level: 1, name: 'Musterstadt-Termine' })).toBeVisible();
  await expect(page.getByRole('link', { name: t('about.submitButton') })).toHaveAttribute('href', /^mailto:/);
  await expect(page.getByRole('heading', { level: 3, name: EVENTS.market })).toBeHidden();

  const source = page.getByRole('link', { name: /Beispiel-Kulturzentrum/ });
  await expect(source).toBeHidden();
  await sources(page).press('Enter');
  await expect(source).toBeVisible();
});

test('the about view has the legal links once, other views have them in the footer', async ({ page }) => {
  const imprint = page.getByRole('link', { name: t('about.imprint') });
  await page.goto(at('about'));
  await expect(imprint).toHaveCount(1);
  await expect(page.locator('#siteFooter')).toBeHidden();

  await page.goto(at('saved'));
  await expect(page.locator('#siteFooter').getByRole('link', { name: t('about.imprint') })).toBeVisible();
});

test('the about view fits on about one phone screen', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(at('about'));
  await expect(page.getByRole('heading', { level: 2, name: t('settings.label') })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollHeight)).toBeLessThan(844 * 1.25);
});

test('the subscribe dialog opens, and Escape closes only the dialog', async ({ page }) => {
  await page.goto(at('about'));
  const opener = page.getByRole('button', { name: t('about.subscribe') });
  await opener.click();

  const dialog = page.getByRole('dialog', { name: t('subscribe.title') });
  await expect(dialog).toBeVisible();
  await expect(dialog.getByRole('link', { name: t('subscribe.open') })).toHaveAttribute('href', /^webcal:/);

  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
  await expect(opener).toBeFocused();
  await expect(page).toHaveURL(at('about'));
});
