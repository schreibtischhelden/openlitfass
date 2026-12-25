// Addresses of the interface languages. check.sh serves the instance in one
// language (E2E_LANGUAGE) with the other one below its prefix.
import { cardHeading, EVENTS, expect, language, pageDirs, t, test } from './fixtures.js';

const other = language === 'de' ? 'en' : 'de';
const otherLocale = other === 'de' ? 'de-DE' : 'en-GB';
const own = pageDirs(language).events;
const prefixed = `/${other}/${pageDirs(other).events}/`;
const names = { de: 'Deutsch', en: 'English' };

// The menu of the header: its button is named after the page language.
const toggle = (page) => page.locator('#languageMenu summary');
const choice = (page, code) => page.locator('#languageMenu').getByRole('link', { name: names[code] });

async function choose(page, code) {
  await toggle(page).click();
  await choice(page, code).click();
}

test('a visitor who prefers the default language stays', async ({ page }) => {
  await page.goto('/#gemerkt');

  await expect(page).toHaveURL(/\/#gemerkt$/);
  await expect(page.locator('html')).toHaveAttribute('lang', language);
});

test.describe('the language menu', () => {
  test('lists every language in its own, the current one marked', async ({ page }) => {
    await page.goto('/');

    await expect(toggle(page)).toContainText(`${t('backend.language.label')}: ${language}`);
    await expect(choice(page, other)).toBeHidden();
    await toggle(page).click();

    for (const code of [language, other]) await expect(choice(page, code)).toHaveAttribute('lang', code);
    await expect(choice(page, language)).toHaveAttribute('aria-current', 'true');
    await expect(choice(page, other)).not.toHaveAttribute('aria-current');
  });

  test('leads to the same view and keeps query and hash', async ({ page }) => {
    await page.goto('/?utm_source=flyer#gemerkt');

    await choose(page, other);

    await expect(page).toHaveURL(new RegExp(`/${other}/\\?utm_source=flyer#gemerkt$`));
    await expect(page.locator('html')).toHaveAttribute('lang', other);
  });

  test('keeps the choice over the browser language', async ({ page }) => {
    await page.goto('/');
    await choose(page, other);
    await expect(page).toHaveURL(new RegExp(`/${other}/$`));

    await page.goto('/');
    await expect(page).toHaveURL(new RegExp(`/${other}/$`));

    // Back to the default language, which the browser also prefers.
    await choose(page, language);
    await expect(page).toHaveURL(/\/$/);
    await expect(page.locator('html')).toHaveAttribute('lang', language);
  });

  test('works on a static page, there and back', async ({ page }) => {
    await page.goto(`/${own}/`);

    await choose(page, other);
    await expect(page).toHaveURL(new RegExp(`${prefixed}$`));
    await choose(page, language);

    await expect(page).toHaveURL(new RegExp(`/${own}/$`));
    await expect(page.locator('html')).toHaveAttribute('lang', language);
  });

  test('opens and closes with the keyboard', async ({ page }) => {
    await page.goto('/');
    await toggle(page).focus();

    await page.keyboard.press('Enter');
    await expect(choice(page, other)).toBeVisible();
    await page.keyboard.press('Escape');

    await expect(choice(page, other)).toBeHidden();
    await expect(toggle(page)).toBeFocused();
  });

  test('closes with a click elsewhere', async ({ page }) => {
    await page.goto('/');
    await toggle(page).click();

    await page.getByRole('heading', { level: 2 }).first().click();

    await expect(choice(page, other)).toBeHidden();
  });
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

  test('the page stays and the menu leads to the other language', async ({ page }) => {
    await page.goto(`/${own}/`);

    await expect(page).toHaveURL(new RegExp(`/${own}/$`));
    await choose(page, other);
    await expect(page).toHaveURL(new RegExp(`${prefixed}$`));
  });
});

// An event with a title of its own in either language (prepare-instance.js):
// the pages of the other language show it, those of the default language don't.
test.describe('a translated event', () => {
  const translated = `Summer party (${other})`;
  const original = EVENTS.festival;
  const heading = (page, name) => page.getByRole('heading', { name, exact: true });

  test('is shown in the language of the app and found by either title', async ({ page }) => {
    await page.goto(`/${other}/`);
    // An event without a translation stays as it is, marked with its language.
    await expect(cardHeading(page, EVENTS.market)).toHaveAttribute('lang', language);

    for (const query of [translated, original]) {
      await page.locator('#searchInput').fill(query);
      await expect(cardHeading(page, translated)).toBeVisible();
      await expect(cardHeading(page, translated)).not.toHaveAttribute('lang');
    }

    await page.goto(`/${other}/#sommerfest-e2e`);
    await expect(page.getByRole('dialog').getByRole('heading', { name: translated, exact: true })).toBeVisible();
  });

  test('keeps its title in the default language', async ({ page }) => {
    const requests = [];
    page.on('request', (request) => requests.push(request.url()));
    await page.goto('/#sommerfest-e2e');

    await expect(page.getByRole('dialog').getByRole('heading', { name: original, exact: true })).toBeVisible();
    expect(requests.filter((url) => url.includes('translations.'))).toEqual([]);
  });

  test('has it on its static page', async ({ page }) => {
    await page.goto(`${prefixed}sommerfest-e2e.html`);
    await expect(heading(page, translated)).toBeVisible();

    await page.goto(`/${own}/sommerfest-e2e.html`);
    await expect(heading(page, original)).toBeVisible();
  });
});
