// Addresses of the interface languages. check.sh serves the instance in one
// language (E2E_LANGUAGE) and offers the other one.
import { at, cardHeading, EVENTS, EVENTS_PATH, expect, language, other, pathOf, t, test } from './fixtures.js';

const otherLocale = other === 'de' ? 'de-DE' : 'en-GB';
const theirs = pathOf('events', other);
const names = { de: 'Deutsch', en: 'English' };

// The menu of the header: its button is named after the page language.
const toggle = (page) => page.locator('#languageMenu summary');
const choice = (page, code) => page.locator('#languageMenu').getByRole('link', { name: names[code] });

async function choose(page, code) {
  await toggle(page).click();
  await choice(page, code).click();
}

test('a visitor who prefers the default language gets it', async ({ page }) => {
  await page.goto('/');

  await expect(page).toHaveURL(EVENTS_PATH);
  await expect(page.locator('html')).toHaveAttribute('lang', language);
});

test.describe('the language menu', () => {
  test('lists every language in its own, the current one marked', async ({ page }) => {
    await page.goto(EVENTS_PATH);

    await expect(toggle(page)).toContainText(`${t('backend.language.label')}: ${language}`);
    await expect(choice(page, other)).toBeHidden();
    await toggle(page).click();

    for (const code of [language, other]) await expect(choice(page, code)).toHaveAttribute('lang', code);
    await expect(choice(page, language)).toHaveAttribute('aria-current', 'true');
    await expect(choice(page, other)).not.toHaveAttribute('aria-current');
  });

  test('leads to the same view and keeps query and hash', async ({ page }) => {
    await page.goto(`${pathOf('places')}?utm_source=flyer#marktplatz`);

    await choose(page, other);

    await expect(page).toHaveURL(`${pathOf('places', other)}?utm_source=flyer#marktplatz`);
    await expect(page.locator('html')).toHaveAttribute('lang', other);
  });

  test('follows the view that the app shows', async ({ page }) => {
    await page.goto(EVENTS_PATH);
    await page.getByRole('navigation', { name: t('backend.nav.label') }).getByRole('link', { name: t('about.label') }).click();
    await expect(page).toHaveURL(pathOf('about'));

    await choose(page, other);

    await expect(page).toHaveURL(pathOf('about', other));
  });

  test('keeps the choice over the browser language', async ({ page }) => {
    await page.goto('/');
    await choose(page, other);
    await expect(page).toHaveURL(theirs);

    await page.goto('/');
    await expect(page).toHaveURL(theirs);

    // Back to the default language, which the browser also prefers.
    await choose(page, language);
    await expect(page).toHaveURL(EVENTS_PATH);
    await expect(page.locator('html')).toHaveAttribute('lang', language);
  });

  test('works on a static page, there and back', async ({ page }) => {
    await page.goto(`${EVENTS_PATH}sommerfest-e2e.html`);

    await choose(page, other);
    await expect(page).toHaveURL(`${theirs}sommerfest-e2e.html`);
    await choose(page, language);

    await expect(page).toHaveURL(`${EVENTS_PATH}sommerfest-e2e.html`);
    await expect(page.locator('html')).toHaveAttribute('lang', language);
  });

  test('opens and closes with the keyboard', async ({ page }) => {
    await page.goto(EVENTS_PATH);
    await toggle(page).focus();

    await page.keyboard.press('Enter');
    await expect(choice(page, other)).toBeVisible();
    await page.keyboard.press('Escape');

    await expect(choice(page, other)).toBeHidden();
    await expect(toggle(page)).toBeFocused();
  });

  test('closes with a click elsewhere', async ({ page }) => {
    await page.goto(EVENTS_PATH);
    await toggle(page).click();

    await page.getByRole('heading', { level: 2 }).first().click();

    await expect(choice(page, other)).toBeHidden();
  });
});

test.describe('with a browser in the other language', () => {
  test.use({ locale: otherLocale });

  test('"/" leads to it and keeps query and hash', async ({ page }) => {
    await page.goto('/?utm_source=flyer#ort/marktplatz');

    await expect(page).toHaveURL(`${pathOf('places', other)}?utm_source=flyer#marktplatz`);
    await expect(page.locator('html')).toHaveAttribute('lang', other);
  });

  test('the app in it loads the data', async ({ page }) => {
    await page.goto('/');

    await expect(page).toHaveURL(theirs);
    await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  });

  test('a page of the default language moves to the same one, query and hash kept', async ({ page }) => {
    await page.goto(`${pathOf('places')}?utm_source=flyer#marktplatz`);
    await expect(page).toHaveURL(`${pathOf('places', other)}?utm_source=flyer#marktplatz`);

    await page.goto(`${EVENTS_PATH}sommerfest-e2e.html`);
    await expect(page).toHaveURL(`${theirs}sommerfest-e2e.html`);
  });

  test('a stored choice wins', async ({ page }) => {
    await page.addInitScript((value) => localStorage.setItem('openlitfass:settings', value),
      JSON.stringify({ v: '0.6.0', rev: 0, language }));

    await page.goto('/');

    await expect(cardHeading(page, EVENTS.market)).toBeVisible();
    await expect(page).toHaveURL(EVENTS_PATH);
    await expect(page.locator('html')).toHaveAttribute('lang', language);
  });

  test('the app in it starts offline', async ({ page, context }) => {
    await page.goto(theirs);
    await page.evaluate(async () => { await navigator.serviceWorker.ready; });
    await context.setOffline(true);

    await page.goto('/');

    await expect(page).toHaveURL(theirs);
    await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  });
});

test('serve moves the default language with its code, with the query', async ({ request }) => {
  const response = await request.get(`/${language}/events/?x=1`, { maxRedirects: 0 });

  expect(response.status()).toBe(301);
  expect(response.headers().location).toBe('../../events/?x=1');
});

test.describe('without JavaScript', () => {
  test.use({ javaScriptEnabled: false, locale: otherLocale });

  test('the page stays and the menu leads to the other language', async ({ page }) => {
    await page.goto(EVENTS_PATH);

    await expect(page).toHaveURL(EVENTS_PATH);
    await choose(page, other);
    await expect(page).toHaveURL(theirs);
  });
});

// An event with a title of its own in either language (prepare-instance.js):
// the pages of the other language show it, those of the default language don't.
test.describe('a translated event', () => {
  const translated = `Summer party (${other})`;
  const original = EVENTS.festival;
  const heading = (page, name) => page.getByRole('heading', { name, exact: true });

  test('is shown in the language of the app and found by either title', async ({ page }) => {
    await page.goto(theirs);
    // An event without a translation stays as it is, marked with its language.
    await expect(cardHeading(page, EVENTS.market)).toHaveAttribute('lang', language);

    for (const query of [translated, original]) {
      await page.locator('#searchInput').fill(query);
      await expect(cardHeading(page, translated)).toBeVisible();
      await expect(cardHeading(page, translated)).not.toHaveAttribute('lang');
    }

    await page.goto(`${theirs}#sommerfest-e2e`);
    await expect(heading(page, translated).filter({ visible: true })).toBeVisible();
  });

  test('keeps its title in the default language', async ({ page }) => {
    const requests = [];
    page.on('request', (request) => requests.push(request.url()));
    await page.goto(at('events', 'sommerfest-e2e'));

    await expect(heading(page, original).filter({ visible: true })).toBeVisible();
    expect(requests.filter((url) => url.includes('translations.'))).toEqual([]);
  });

  test('has it on its static page', async ({ page }) => {
    await page.goto(`${theirs}sommerfest-e2e.html`);
    await expect(heading(page, translated)).toBeVisible();

    await page.goto(`${EVENTS_PATH}sommerfest-e2e.html`);
    await expect(heading(page, original)).toBeVisible();
  });
});
