// The page for unknown addresses (404.html): the same file from serve and from
// static hosting.
import { cardHeading, EVENTS, EVENTS_PATH, expect, language, pageDirs, t, test } from './fixtures.js';

test.use({ serviceWorkers: 'block' });

const other = language === 'de' ? 'en' : 'de';
const GONE = `${EVENTS_PATH}laengst-vorbei.html`;
const heading = (page) => page.getByRole('heading', { level: 1 });

test('an event that is gone: status, message, frame and the way on', async ({ page }) => {
  const response = await page.goto(GONE);

  expect(response.status()).toBe(404);
  await expect(heading(page)).toHaveText(t('missing.page'));
  await expect(page.getByText(t('missing.pageHint'))).toBeVisible();
  // The styles are found from any depth.
  await expect(page.locator('.app-header')).not.toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');
  await expect(page.getByRole('contentinfo').or(page.locator('.site-footer'))).toBeVisible();
  const navigation = page.getByRole('navigation', { name: t('backend.nav.label') });
  await expect(navigation.getByRole('link')).toHaveText([t('list.heading'), t('place.heading'), t('list.savedHeading'), t('about.label')]);
  await page.getByRole('link', { name: t('list.showEvents') }).click();

  await expect(page).toHaveURL(/^[^/]+\/\/[^/]+\/$/);
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
});

test('serve sends the file that static hosting sends', async ({ request }) => {
  const headers = { accept: 'text/html' };
  const answer = await request.get('/a/b/c', { headers });

  expect(answer.status()).toBe(404);
  expect(await answer.text()).toBe(await (await request.get('/404.html', { headers })).text());
});

test('below a prefix the page has that language', async ({ page }) => {
  await page.goto(`/${other}/${pageDirs(other).events}/laengst-vorbei.html`);

  await expect(page.locator('html')).toHaveAttribute('lang', other);
  await expect(page.locator('.empty-state .btn')).toHaveAttribute('href', `/${other}/`);
});

test('static hosting has one page for all: it leads to that of the language', async ({ page, request }) => {
  const body = await (await request.get('/404.html')).text();
  await page.route(`**/${other}/weg`, (route) => route.fulfill({ status: 404, contentType: 'text/html', body }));
  await page.goto(`/${other}/weg`);

  await expect(page).toHaveURL(new RegExp(`/${other}/404\\.html$`));
  await expect(page.locator('html')).toHaveAttribute('lang', other);
});

test.describe('without JavaScript', () => {
  test.use({ javaScriptEnabled: false });

  test('the message and the other language are there', async ({ page }) => {
    await page.goto(GONE);

    await expect(heading(page)).toHaveText(t('missing.page'));
    await page.locator('#languageMenu summary').click();
    await page.locator(`#languageMenu a[hreflang="${other}"]`).click();
    await expect(page.locator('html')).toHaveAttribute('lang', other);
    await expect(page.locator('.empty-state__title')).toBeVisible();
  });
});
