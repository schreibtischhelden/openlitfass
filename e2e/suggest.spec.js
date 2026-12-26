import { at, cardHeading, EVENTS, EVENTS_PATH, expect, t, test } from './fixtures.js';

test('the arrow keys go through the suggestions and wrap', async ({ page }) => {
  await page.goto(EVENTS_PATH);
  const search = page.getByRole('combobox', { name: t('backend.search.label') });
  await search.fill('markt');
  const options = page.getByRole('listbox', { name: t('backend.search.suggestions') }).getByRole('option');
  await expect(options.nth(2)).toBeVisible();
  const selected = (option) => expect(option).toHaveAttribute('aria-selected', 'true');

  await search.press('ArrowUp');
  await selected(options.last());
  await search.press('ArrowDown');
  await selected(options.first());
  await search.press('ArrowUp');
  await selected(options.last());

  await search.fill('mark');
  await search.press('ArrowDown');
  await selected(options.first());
});

test.describe('with near-duplicates', () => {
  // The service worker would answer before the route below.
  test.use({ serviceWorkers: 'block' });

  const KINDS = ['groupPlaces', 'groupCategories', 'groupEvents'].map((name) => t(`search.${name}`));
  const field = (page) => page.getByRole('combobox', { name: t('backend.search.label') });
  const list = (page) => page.getByRole('listbox', { name: t('backend.search.suggestions') });
  const group = (page, name) => list(page).getByRole('group', { name, exact: true });
  const heading = (page) => page.getByRole('heading', { level: 1 });
  const events = (count) => t('list.eventCount', { count });

  test.beforeEach(async ({ page }) => {
    await page.route('**/data/events.json', async (route) => {
      const response = await route.fetch();
      const data = await response.json();
      const market = data.events.find((event) => event.title === EVENTS.market);
      const again = ['FLOHMARKT am Marktplatz', 'Flohmarkt am Markt-Platz!'];
      data.events.push(...again.map((title, i) => ({ ...market, id: `again-${i}`, title })));
      data.events.push({ ...market, id: 'mention', title: 'Kaffeeklatsch', description: `Nach dem ${EVENTS.market}` });
      await route.fulfill({ response, json: data });
    });
    await page.goto(EVENTS_PATH);
    await field(page).fill('markt');
  });

  test('a term shows places, categories and events in groups', async ({ page }) => {
    await expect(list(page).getByRole('group')).toHaveCount(3);
    for (const name of KINDS) await expect(group(page, name).getByText(name, { exact: true })).toBeVisible();
    await expect(group(page, KINDS[0]).getByRole('option', { name: /^Marktplatz / })).toHaveCount(1);
    await expect(group(page, KINDS[1]).getByRole('option')).toHaveText([/^\s*Markt\s/]);
    await expect(group(page, KINDS[2]).getByRole('option', { name: /flohmarkt/i })).toHaveCount(1);
    await expect(group(page, KINDS[2]).getByRole('option', { name: `${EVENTS.market} ${events(3)}` })).toBeVisible();
    for (const name of KINDS) expect(await group(page, name).getByRole('option').count()).toBeLessThanOrEqual(3);
  });

  test('a place opens its page', async ({ page }) => {
    await group(page, KINDS[0]).getByRole('option', { name: /^Marktplatz / }).click();
    await expect(page).toHaveURL(at('places', 'marktplatz'));
    await expect(heading(page)).toHaveText('Marktplatz');
    await expect(heading(page)).toBeFocused();
  });

  test('a category becomes a filter', async ({ page }) => {
    await group(page, KINDS[1]).getByRole('option').click();
    await expect(page.getByRole('button', { name: `Markt – ${t('common.remove')}` })).toBeVisible();
    await expect(field(page)).toHaveValue('');
    await expect(cardHeading(page, EVENTS.market)).toHaveCount(2);
    await expect(cardHeading(page, EVENTS.sport)).toBeHidden();
  });

  test('a title shows its events, the last line every hit', async ({ page }) => {
    await group(page, KINDS[2]).getByRole('option', { name: EVENTS.market }).click();
    await expect(heading(page)).toHaveText(t('search.hitsTitle', { count: 3, query: EVENTS.market }));
    await expect(page.locator('#eventGroups').getByRole('heading', { level: 3 })).toHaveCount(3);

    await field(page).press('ArrowDown');
    await field(page).press('ArrowUp');
    const all = list(page).getByRole('option').last();
    await expect(all).toHaveText(t('search.showAll', { query: EVENTS.market }));
    await expect(all).toHaveAttribute('aria-selected', 'true');
    await field(page).press('Enter');
    await expect(list(page)).toBeHidden();
    await expect(cardHeading(page, 'Kaffeeklatsch')).toBeVisible();
  });

  test('a search for one title stays as it was after a visit to the places', async ({ page }) => {
    await group(page, KINDS[2]).getByRole('option', { name: EVENTS.market }).click();
    const hits = t('search.hitsTitle', { count: 3, query: EVENTS.market });
    await expect(heading(page)).toHaveText(hits);

    await page.getByRole('link', { name: t('place.heading'), exact: true }).click();
    await expect(page.getByRole('combobox', { name: t('search.placesLabel') })).toHaveValue('');
    await page.getByRole('link', { name: t('list.heading'), exact: true }).click();
    await expect(heading(page)).toHaveText(hits);
    await expect(field(page)).toHaveValue(EVENTS.market);
  });
});

test('a search names its term, the number of hits and the days', async ({ page }) => {
  await page.goto(EVENTS_PATH);
  const heading = page.getByRole('heading', { level: 1 });
  await expect(heading).toHaveClass(/sr-only/);
  const search = page.getByRole('combobox', { name: t('backend.search.label') });
  await search.fill('Pflanzentausch');
  await expect(heading).toHaveText(t('search.hits', { count: 1, query: 'Pflanzentausch' }));
  await expect(heading).not.toHaveClass(/sr-only/);
  await expect(page.getByText(t('search.allDays'))).toBeVisible();

  await search.fill('');
  await expect(heading).toHaveClass(/sr-only/);
  await expect(page.getByText(t('search.allDays'))).toHaveCount(0);
});

test.describe('on a slow connection', () => {
  test.use({ serviceWorkers: 'block' });

  test('a term typed before the app is ready gets its suggestions', async ({ page }) => {
    let answer;
    const typed = new Promise((resolve) => { answer = resolve; });
    await page.route('**/data/events.json', async (route) => { await typed; await route.continue(); });
    await page.goto(EVENTS_PATH, { waitUntil: 'commit' });
    await page.getByRole('combobox', { name: t('backend.search.label') }).fill('flohm');
    answer();
    await expect(page.getByRole('option', { name: EVENTS.market })).toBeVisible();
  });
});
