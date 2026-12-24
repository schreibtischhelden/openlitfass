// Addresses of the interface languages. check.sh serves the instance in one
// language (E2E_LANGUAGE) with the other one below its prefix.
import { cardHeading, EVENTS, expect, language, pageDirs, test } from './fixtures.js';

const other = language === 'de' ? 'en' : 'de';
const otherLocale = other === 'de' ? 'de-DE' : 'en-GB';
const own = pageDirs(language).events;
const prefixed = `/${other}/${pageDirs(other).events}/`;

test('a visitor who prefers the default language stays', async ({ page }) => {
  await page.goto('/#gemerkt');

  await expect(page).toHaveURL(/\/#gemerkt$/);
  await expect(page.locator('html')).toHaveAttribute('lang', language);
});

test.describe('with a browser in the other language', () => {
  test.use({ locale: otherLocale });

  test('the app moves to it and keeps query and hash', async ({ page }) => {
    await page.goto('/?utm_source=flyer#gemerkt');

    await expect(page).toHaveURL(new RegExp(`/${other}/\\?utm_source=flyer#gemerkt$`));
    await expect(page.locator('html')).toHaveAttribute('lang', other);
  });

  test('the app below the prefix loads the data', async ({ page }) => {
    await page.goto('/');

    await expect(page).toHaveURL(new RegExp(`/${other}/$`));
    await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  });

  test('a static page moves to the same page', async ({ page }) => {
    await page.goto(`/${own}/`);

    await expect(page).toHaveURL(new RegExp(`${prefixed}$`));
    await page.getByRole('link', { name: EVENTS.market }).click();
    await expect(page).toHaveURL(new RegExp(`${prefixed}[^/]+\\.html$`));
  });

  test('a stored choice wins', async ({ page }) => {
    await page.addInitScript((value) => localStorage.setItem('openlitfass:settings', value),
      JSON.stringify({ v: '0.6.0', rev: 0, language }));

    await page.goto('/');

    await expect(cardHeading(page, EVENTS.market)).toBeVisible();
    await expect(page).toHaveURL(/\/$/);
    await expect(page.locator('html')).toHaveAttribute('lang', language);
  });

  test('the app below the prefix starts offline', async ({ page, context }) => {
    await page.goto(`/${other}/`);
    await page.evaluate(async () => { await navigator.serviceWorker.ready; });
    await context.setOffline(true);

    await page.goto('/');

    await expect(page).toHaveURL(new RegExp(`/${other}/$`));
    await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  });
});

test('the prefixed default language is moved to the unprefixed address', async ({ request }) => {
  const response = await request.get(`/${language}/${own}/?x=1`, { maxRedirects: 0 });

  expect(response.status()).toBe(301);
  expect(response.headers().location).toBe(`../../${own}/?x=1`);
});

test.describe('without JavaScript', () => {
  test.use({ javaScriptEnabled: false, locale: otherLocale });

  test('the page stays and lists the other language', async ({ page }) => {
    await page.goto(`/${own}/`);

    await expect(page).toHaveURL(new RegExp(`/${own}/$`));
    await page.locator(`a[hreflang="${other}"]`).click();
    await expect(page).toHaveURL(new RegExp(`${prefixed}$`));
  });
});
