import { cardHeading, EVENTS, expect, test, t } from './fixtures.js';

const sources = (page) => page.locator('summary', { hasText: t('about.sourceCount', { count: 4 }) });

test('the about view names the site first and keeps its sources collapsed', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('navigation', { name: t('backend.nav.label') }).getByRole('link', { name: t('about.label') }).click();

  await expect(page.getByRole('heading', { level: 1, name: 'example.events' })).toBeVisible();
  await expect(page.getByRole('link', { name: t('about.submitButton') })).toHaveAttribute('href', /^mailto:/);
  await expect(page.getByRole('heading', { level: 3, name: EVENTS.market })).toBeHidden();

  const source = page.getByRole('link', { name: /Beispiel-Kulturzentrum/ });
  await expect(source).toBeHidden();
  await sources(page).press('Enter');
  await expect(source).toBeVisible();
});

test('the about view has the legal links once, other views have them in the footer', async ({ page }) => {
  const imprint = page.getByRole('link', { name: t('about.imprint') });
  await page.goto('/#ueber');
  await expect(imprint).toHaveCount(1);
  await expect(page.locator('#siteFooter')).toBeHidden();

  await page.goto('/#gemerkt');
  await expect(page.locator('#siteFooter').getByRole('link', { name: t('about.imprint') })).toBeVisible();
});

test('the about view fits on about one phone screen', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/#ueber');
  await expect(page.getByRole('heading', { level: 2, name: t('settings.label') })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollHeight)).toBeLessThan(844 * 1.25);
});

test('the subscribe dialog opens, and Escape closes only the dialog', async ({ page }) => {
  await page.goto('/#ueber');
  const opener = page.getByRole('button', { name: t('about.subscribe') });
  await opener.click();

  const dialog = page.getByRole('dialog', { name: t('subscribe.title') });
  await expect(dialog).toBeVisible();
  await expect(dialog.getByRole('link', { name: t('subscribe.open') })).toHaveAttribute('href', /^webcal:/);

  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
  await expect(opener).toBeFocused();
  expect(new URL(page.url()).hash).toBe('#ueber');
});

test('the arrow keys do not page the list behind the subscribe dialog', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('button', { name: t('filter.label'), exact: true }).click();
  await page.getByRole('button', { name: t('backend.filter.subscribe') }).click();
  await page.keyboard.press('ArrowRight');
  await page.keyboard.press('Escape');
  await expect(page.getByRole('dialog', { name: t('subscribe.title') })).toBeHidden();
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  expect(new URL(page.url()).hash).toBe('');
});
