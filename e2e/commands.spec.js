import { at, card, cardHeading, EVENTS, EVENTS_PATH, expect, language, pathOf, t, test } from './fixtures.js';

// The commands of the instance language and the English ones; the suite runs
// with either as the language of the instance.
const own = { events: t('backend.command.events'), places: t('backend.command.places') };
const field = (page) => page.getByRole('combobox', { name: t('backend.search.label') });
const list = (page) => page.getByRole('listbox', { name: t('backend.search.suggestions') });
const options = (page) => list(page).getByRole('option');
const hint = (page) => page.locator('#searchHint');
const word = (name) => t(`backend.command.${name}`);
const chip = (page, name) => page.getByRole('button', { name: `${name} – ${t('common.remove')}` });

test('a slash shows the sections, one line per language', async ({ page }) => {
  await page.goto(EVENTS_PATH);
  await field(page).fill('/');
  const rows = [[own.events, own.places, word('saved'), word('about'), word('settings')]];
  if (language !== 'en') rows.push(['events', 'places', 'saved', 'about', 'settings']);
  await expect(options(page)).toHaveText(rows.flat().map((name) => `/${name}`));
  await expect(list(page).locator('.sg-group')).toHaveCount(rows.length);
  // The list behind it is not searched for the command.
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  await expect(page.getByRole('heading', { level: 1 })).toHaveClass(/sr-only/);
});

for (const name of ['places', 'saved', 'about', 'settings']) {
  test(`/${name} opens its section in both languages`, async ({ page }) => {
    for (const command of [name, name === 'places' ? own.places : word(name)]) {
      await page.goto(EVENTS_PATH);
      await field(page).fill(`/${command}`);
      await field(page).press('Enter');
      await expect(page).toHaveURL(at(name));
      // The field has another name on the places.
      await expect(page.locator('#searchInput')).toHaveValue('');
    }
  });
}

test('a command built from the suggestions filters the events', async ({ page }) => {
  await page.goto(at('about'));
  await field(page).fill('/');
  await options(page).filter({ hasText: `/${own.events}` }).click();
  await expect(field(page)).toHaveValue(`/${own.events} `);
  await options(page).filter({ hasText: `${word('category')}:` }).click();
  await field(page).pressSequentially('spo');
  await expect(options(page)).toHaveText([/^\s*Sport\s/]);
  await field(page).press('ArrowDown');
  await field(page).press('Enter');
  await expect(field(page)).toHaveValue(`/${own.events} ${word('category')}:sport `);
  await expect(page).toHaveURL(at('about'));
  await field(page).press('Enter');

  await expect(page).not.toHaveURL(at('about'));
  await expect(chip(page, 'Sport')).toBeVisible();
  await expect(cardHeading(page, EVENTS.sport)).toBeVisible();
  await expect(cardHeading(page, EVENTS.market)).toBeHidden();
  await expect(field(page)).toHaveValue('');
});

test('a command replaces the filters and can name the period', async ({ page }) => {
  await page.goto(EVENTS_PATH);
  await field(page).fill('/events category:sport');
  await field(page).press('Enter');
  await expect(chip(page, 'Sport')).toBeVisible();
  await field(page).fill('/events date:week');
  await field(page).press('Enter');
  await expect(chip(page, 'Sport')).toHaveCount(0);
  await expect(page).toHaveURL(new RegExp(`${pathOf('period')}#`));
  await expect(cardHeading(page, EVENTS.tomorrow)).toBeVisible();

  // From another view, with its own entry in the history.
  await page.goto(at('about'));
  await field(page).fill('/events date:weekend');
  await field(page).press('Enter');
  await expect(page).toHaveURL(new RegExp(`${pathOf('weekend')}#`));
  await expect(page.locator('#viewList')).toBeVisible();
  await page.goBack();
  await expect(page).toHaveURL(at('about'));
});

test('a place leaves its events, and the chip takes it away', async ({ page }) => {
  await page.goto(EVENTS_PATH);
  await field(page).fill(`/${own.events} ${word('place')}:marktplatz`);
  await field(page).press('Enter');
  await expect(chip(page, 'Marktplatz')).toBeVisible();
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  await expect(cardHeading(page, EVENTS.sport)).toBeHidden();
  await chip(page, 'Marktplatz').click();
  await expect(cardHeading(page, EVENTS.sport)).toBeVisible();
});

test('the saved events are filtered and say so', async ({ page }) => {
  await page.goto(EVENTS_PATH);
  for (const title of [EVENTS.market, EVENTS.sport]) await page.getByRole('button', { name: `${t('event.save')}: ${title}` }).click();
  await field(page).fill('/saved category:sport');
  await field(page).press('Enter');
  await expect(page).toHaveURL(at('saved'));
  await expect(page.locator('#resultCount')).toHaveText(t('list.savedFiltered', { count: 1, total: 2 }));
  await expect(cardHeading(page, EVENTS.sport)).toBeVisible();
  await expect(cardHeading(page, EVENTS.market)).toBeHidden();
  await chip(page, 'Sport').click();
  await expect(page.locator('#resultCount')).toHaveText(t('list.eventCount', { count: 2 }));
  // The list has filters of its own.
  await page.goto(EVENTS_PATH);
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
});

test('a category filters the places', async ({ page }) => {
  await page.goto(EVENTS_PATH);
  await field(page).fill(`/${own.places} ${word('category')}:garten`);
  await field(page).press('Enter');
  await expect(page).toHaveURL(at('places'));
  await expect(cardHeading(page, 'Gemeinschaftsgarten')).toBeVisible();
  await expect(cardHeading(page, 'Marktplatz')).toBeHidden();
});

test('what does not fit is named, and Enter keeps the command', async ({ page }) => {
  await page.goto(EVENTS_PATH);
  await field(page).fill('/events category:chess');
  await expect(hint(page)).toHaveText(t('command.unknownValue', { word: 'chess', key: 'category' }));
  await expect(options(page).first()).toBeVisible();
  await field(page).press('Enter');
  await expect(field(page)).toHaveValue('/events category:chess');
  await expect(list(page)).toBeVisible();

  await field(page).fill('/events cat');
  await expect(hint(page)).toBeEmpty();
  await field(page).press('Enter');
  await expect(hint(page)).toHaveText(t('command.unknownFilter', { word: 'cat' }));

  await field(page).fill('/nowhere');
  await expect(hint(page)).toHaveText(t('command.unknownSection', { word: '/nowhere' }));
});

test('a slash after a search shows the list again', async ({ page }) => {
  await page.goto(EVENTS_PATH);
  await field(page).fill('Pflanzentausch');
  await expect(cardHeading(page, EVENTS.market)).toBeHidden();
  await field(page).fill('/');
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
});

test.describe('with a position', () => {
  test.use({ geolocation: { latitude: 51.16, longitude: 10.45 }, permissions: ['geolocation'] });

  test('a distance filters by the position', async ({ page }) => {
    await page.goto(EVENTS_PATH);
    await field(page).fill('/events location:3 km');
    await field(page).press('Enter');
    await expect(chip(page, t('near.radiusLong', { km: 3 }))).toBeVisible();
  });

  test('a distance filters the places', async ({ page }) => {
    await page.goto(EVENTS_PATH);
    await field(page).fill('/places location:3km');
    await field(page).press('Enter');
    await expect(cardHeading(page, 'Marktplatz')).toBeVisible();
    await expect(cardHeading(page, 'Alte Linde')).toBeHidden();
    await expect(page.locator('#viewPlaces')).toContainText(t('place.hiddenNoCoords', { count: 1 }));
    await chip(page, t('near.radiusLong', { km: 3 })).click();
    await expect(cardHeading(page, 'Alte Linde')).toBeVisible();
  });
});

test('without a position a distance says so', async ({ page, browserName }) => {
  test.skip(browserName !== 'chromium', 'only Chromium denies it without asking');
  // The filters, which explain it, are closed in a narrow window.
  await page.setViewportSize({ width: 375, height: 800 });
  await page.goto(EVENTS_PATH);
  await page.getByRole('button', { name: t('backend.search.open') }).click();
  await field(page).fill('/events location:3km');
  await field(page).press('Enter');
  await expect(page.locator('#toast')).toHaveText(t('near.denied'));
});

test('a command typed on the places leads to the events', async ({ page }) => {
  await page.goto(at('places'));
  const search = page.getByRole('combobox', { name: t('search.placesLabel') });
  await search.fill('garten');
  await search.fill('/events category:sport');
  await expect(options(page).first()).toHaveText(new RegExp(t('command.show')));
  await search.press('Enter');
  await expect(chip(page, 'Sport')).toBeVisible();
  await expect(field(page)).toHaveValue('');
  await expect(field(page)).toHaveAttribute('placeholder', t('backend.search.placeholder'));
  // The search of the places is over, too.
  await page.getByRole('link', { name: t('place.heading'), exact: true }).click();
  await expect(search).toHaveValue('');
});

test('a feature of a place filters the places and holds for its events', async ({ page }) => {
  const family = t('attribute.family');
  await page.goto(EVENTS_PATH);
  await field(page).fill(`/${own.places} ${word('feature')}:${word('family')}`);
  await field(page).press('Enter');
  await expect(cardHeading(page, 'Gemeinschaftsgarten')).toBeVisible();
  await expect(cardHeading(page, 'Marktplatz')).toBeHidden();
  await chip(page, family).click();
  await expect(cardHeading(page, 'Marktplatz')).toBeVisible();

  // The event inherits it: the filter of the list finds it.
  await page.goto(EVENTS_PATH);
  // The command needs the places, so only the app that has loaded them.
  await expect(card(page, EVENTS.market)).toBeVisible();
  await field(page).fill(`/events date:tomorrow place:gemeinschaftsgarten feature:family`);
  await field(page).press('Enter');
  await expect(cardHeading(page, EVENTS.tomorrow)).toBeVisible();

  await page.goto(at('places', 'gemeinschaftsgarten'));
  await expect(page.locator('#viewPlace .place-features')).toHaveText(family);
});

test('a date lists the places open then and counts those without hours', async ({ page }) => {
  await page.goto(EVENTS_PATH);
  await expect(card(page, EVENTS.market)).toBeVisible();
  await field(page).fill(`/${own.places} ${word('date')}:${word('week')}`);
  await field(page).press('Enter');
  // Marktplatz is open daily, the garden never; the lime tree has no hours.
  await expect(cardHeading(page, 'Marktplatz')).toBeVisible();
  await expect(cardHeading(page, 'Gemeinschaftsgarten')).toBeHidden();
  await expect(cardHeading(page, 'Alte Linde')).toBeHidden();
  await expect(page.locator('#viewPlaces')).toContainText(t('place.unknownHours', { count: 1 }));
  await page.getByRole('button', { name: t('place.showUnknownHours'), exact: true }).click();
  await expect(cardHeading(page, 'Alte Linde')).toBeVisible();
  await chip(page, t('filter.week')).click();
  await expect(cardHeading(page, 'Gemeinschaftsgarten')).toBeVisible();
});
