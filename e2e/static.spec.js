// The static pages (OL_STATIC_PAGES) work without JavaScript.
import { EVENTS, EVENTS_PATH, expect, test, t } from './fixtures.js';

test.use({ javaScriptEnabled: false });

test('a static event page renders and its links work', async ({ page, request }) => {
  await page.goto(EVENTS_PATH);
  await expect(page.getByRole('heading', { level: 1, name: t('backend.list.title') })).toBeVisible();
  await page.getByRole('link', { name: EVENTS.market }).click();

  await expect(page).toHaveURL(new RegExp(`${EVENTS_PATH}[^/]+\\.html$`));
  await expect(page.getByRole('heading', { level: 1, name: EVENTS.market })).toBeVisible();
  await expect(page.getByRole('link', { name: new RegExp(t('event.toOrganiser')) })).toHaveAttribute('href', 'https://example.org/flohmarkt');

  // Every link to the site itself answers; external ones are not followed.
  const hrefs = await page.getByRole('link').evaluateAll((links) => links.map((link) => link.href));
  const own = [...new Set(hrefs.filter((href) => href.startsWith(new URL(page.url()).origin)))];
  expect(own.length).toBeGreaterThan(0);
  for (const href of own) await expect(await request.get(href), href).toBeOK();

  await page.getByRole('link', { name: `‹ ${t('backend.list.title')}` }).click();
  await expect(page.getByRole('heading', { level: 1, name: t('backend.list.title') })).toBeVisible();
});

test.describe('with JavaScript', () => {
  test.use({ javaScriptEnabled: true });

  test('"Im Kalender ansehen" opens the event in the app', async ({ page }) => {
    await page.goto(EVENTS_PATH);
    await page.getByRole('link', { name: EVENTS.market }).click();
    await page.getByRole('link', { name: t('backend.event.openInCalendar') }).click();

    await expect(page.getByRole('heading', { level: 1, name: EVENTS.market })).toBeVisible();
    await expect(page.getByRole('button', { name: t('event.back'), exact: true })).toBeVisible();
  });
});
