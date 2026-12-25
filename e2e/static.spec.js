// The static pages (OL_STATIC_PAGES) work without JavaScript and have the
// frame and the blocks of the app.
import { cardHeading, EVENTS, EVENTS_PATH, expect, language, pageDirs, test, t } from './fixtures.js';

const day = process.env.E2E_DATE;
// 100 days ahead, see prepare-instance.js: the months between are empty.
const festivalDay = new Date(Date.parse(day) + 100 * 24 * 60 * 60 * 1000).toISOString().slice(0, 10);
const monthPath = (date) => `${EVENTS_PATH}${date.slice(0, 7)}/`;
const monthName = (date) => new Date(date).toLocaleDateString(language === 'de' ? 'de-DE' : 'en-GB', { month: 'long', year: 'numeric', timeZone: 'UTC' });

const title = (page, name) => page.getByRole('heading', { level: 1, name });
const navigation = (page) => page.getByRole('navigation', { name: t('backend.nav.label') });
const search = (page) => page.getByRole('searchbox', { name: t('backend.search.label') });

async function requireLinksAnswer(page, request) {
  const hrefs = await page.getByRole('link').evaluateAll((links) => links.map((link) => link.href));
  const own = [...new Set(hrefs.filter((href) => href.startsWith(new URL(page.url()).origin)))];
  expect(own.length).toBeGreaterThan(0);
  for (const href of own) await expect(await request.get(href), href).toBeOK();
}

test.describe('without JavaScript', () => {
  test.use({ javaScriptEnabled: false });

  test('a static event page renders and its links work', async ({ page, request }) => {
    await page.goto(EVENTS_PATH);
    await expect(title(page, t('backend.list.week'))).toBeVisible();
    await page.getByRole('link', { name: EVENTS.market }).click();

    await expect(page).toHaveURL(new RegExp(`${EVENTS_PATH}[^/]+\\.html$`));
    await expect(title(page, EVENTS.market)).toBeVisible();
    await expect(page.getByRole('link', { name: new RegExp(t('event.toOrganiser')) })).toHaveAttribute('href', 'https://api.musterstadt.example/flohmarkt');
    await requireLinksAnswer(page, request);

    await page.getByRole('main').getByRole('link', { name: monthName(day) }).click();
    await expect(page).toHaveURL(new RegExp(`${monthPath(day)}#${day}$`));
    await expect(title(page, t('backend.list.month', { month: monthName(day) }))).toBeVisible();
  });

  test('the months lead to each other, an empty one to the next events', async ({ page, request }) => {
    await page.goto(monthPath(festivalDay));
    await requireLinksAnswer(page, request);
    await page.getByRole('link', { name: new RegExp(`^${t('backend.list.previousMonth')}:`) }).click();

    await expect(page.getByText(t('backend.list.monthEmpty'))).toBeVisible();
    await page.getByRole('link', { name: t('backend.list.nextEvents', { month: monthName(festivalDay) }) }).click();

    await expect(page).toHaveURL(new RegExp(`${monthPath(festivalDay)}$`));
    await expect(page.getByRole('link', { name: EVENTS.festival })).toBeVisible();
    await expect(page.getByRole('link', { name: new RegExp(`^${t('backend.list.nextMonth')}:`) })).toHaveCount(0);
  });

  test('only what works without it is shown', async ({ page }) => {
    await page.goto(EVENTS_PATH);

    await expect(page.locator('.needs-script').first()).toBeAttached();
    for (const element of await page.locator('.needs-script').all()) await expect(element).toBeHidden();
    await navigation(page).getByRole('link', { name: t('place.heading') }).click();
    await expect(page).toHaveURL(new RegExp(`/${pageDirs(language).places}/$`));
    await expect(title(page, t('place.heading'))).toBeVisible();
    await page.getByRole('link', { name: 'Marktplatz' }).click();
    await expect(title(page, 'Marktplatz')).toBeVisible();
  });
});

test.describe('the way into the app', () => {
  test('leads to the same event with the same facts', async ({ page }) => {
    const facts = () => page.locator('.fact-list > div').allInnerTexts();
    const icons = () => page.locator('.fact-list path').evaluateAll((paths) => paths.map((path) => path.getAttribute('d')));
    await page.goto(EVENTS_PATH);
    await page.getByRole('link', { name: EVENTS.market }).click();
    await expect(title(page, EVENTS.market)).toBeVisible();
    const [staticFacts, staticIcons] = [await facts(), await icons()];
    expect(staticFacts.length).toBeGreaterThan(1);

    await page.getByRole('link', { name: t('backend.event.openInCalendar') }).click();

    await expect(page.getByRole('button', { name: t('event.back'), exact: true })).toBeVisible();
    await expect(title(page, EVENTS.market)).toBeVisible();
    // The app adds the distance in time below the date.
    const appFacts = await facts();
    expect(appFacts.map((fact) => fact.split('\n')[0])).toEqual(staticFacts.map((fact) => fact.split('\n')[0]));
    expect(await icons()).toEqual(staticIcons);
  });

  test('"all events on this day" opens the app on that day', async ({ page }) => {
    await page.goto(EVENTS_PATH);
    await page.getByRole('link', { name: EVENTS.tomorrow }).click();
    await page.getByRole('link', { name: t('backend.event.sameDay') }).click();

    await expect(cardHeading(page, EVENTS.tomorrow)).toBeVisible();
    await expect(cardHeading(page, EVENTS.market)).toHaveCount(0);
  });

  test('a month opens as a period', async ({ page }) => {
    await page.goto(monthPath(festivalDay));
    await page.getByRole('link', { name: t('backend.list.interactive') }).click();

    await expect(cardHeading(page, EVENTS.festival)).toBeVisible();
  });
});

test.describe('the search field', () => {
  test('opens the app with the hits', async ({ page }) => {
    await page.setViewportSize({ width: 1024, height: 800 });
    await page.goto(monthPath(day));
    await search(page).fill('Sommerfest');
    await search(page).press('Enter');

    await expect(cardHeading(page, EVENTS.festival)).toBeVisible();
    await expect(page.getByRole('combobox', { name: t('backend.search.label') })).toHaveValue('Sommerfest');
    // A reload does not search again.
    await expect(page).not.toHaveURL(/suche=/);
  });

  test('opens with the lens in a narrow window and stays open in the app', async ({ page }) => {
    await page.setViewportSize({ width: 320, height: 640 });
    await page.goto(EVENTS_PATH);
    await expect(search(page)).toBeHidden();
    await page.getByRole('link', { name: t('backend.search.open') }).click();
    await expect(search(page)).toBeFocused();
    await search(page).fill('Sommerfest');
    await search(page).press('Enter');

    await expect(cardHeading(page, EVENTS.festival)).toBeVisible();
    await expect(page.getByRole('combobox', { name: t('backend.search.label') })).toBeVisible();
  });

  test('runs a command', async ({ page }) => {
    await page.setViewportSize({ width: 1024, height: 800 });
    await page.goto(EVENTS_PATH);
    await search(page).fill(`/${t('place.heading').toLowerCase()}`);
    await search(page).press('Enter');

    await expect(title(page, t('place.heading'))).toBeVisible();
    await expect(page).toHaveURL(/\/#orte/);
  });
});

test.describe('the frame', () => {
  test('changes the colour scheme and keeps it', async ({ page }) => {
    await page.emulateMedia({ colorScheme: 'light' });
    await page.goto(EVENTS_PATH);
    await page.getByRole('button', { name: t('theme.toDark') }).click();
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');

    await page.goto(monthPath(day));
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
    await expect(page.getByRole('button', { name: t('theme.toDark') })).toHaveAttribute('aria-pressed', 'true');
  });

  for (const width of [320, 1280]) {
    test(`a jump to a day at ${width}px leaves its heading in sight`, async ({ page }) => {
      await page.setViewportSize({ width, height: 500 });
      await page.goto(monthPath(day));
      const tomorrow = page.locator('.day-heading').last();
      await page.locator('.chip-links--days a').last().click();

      const covered = await tomorrow.evaluate((heading) => {
        const box = heading.getBoundingClientRect();
        const top = document.elementFromPoint(box.left + 5, box.top + box.height / 2);
        return !heading.contains(top);
      });
      expect(covered).toBe(false);
    });
  }

  for (const path of [EVENTS_PATH, monthPath(day), `/${pageDirs(language).places}/`, `/${pageDirs(language).places}/marktplatz.html`]) {
    test(`${path.replace(/\d{4}-\d{2}/, 'month')} fits into 320px`, async ({ page }) => {
      await page.setViewportSize({ width: 320, height: 640 });
      await page.goto(path);
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
    });
  }
});
