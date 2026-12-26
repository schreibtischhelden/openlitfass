// The days of a period next to each other in windows from 80rem on.
import { at, cardHeading, expect, t, test } from './fixtures.js';

// The service worker would answer before the route below.
test.use({ serviceWorkers: 'block' });

const DAY_MS = 24 * 60 * 60 * 1000;
const day = (offset) => new Date(Date.parse(process.env.E2E_DATE) + offset * DAY_MS).toISOString().slice(0, 10);

// Today with 14 events from 8:00 on, tomorrow with two, one day without any,
// one event on each of the days after.
test.beforeEach(async ({ page }) => {
  await page.route('**/data/events.json', async (route) => {
    const response = await route.fetch();
    const data = await response.json();
    const model = data.events.find((event) => event.date === process.env.E2E_DATE);
    const event = (offset, i, more = {}) => ({
      ...model, id: `event-${offset}-${i}`, title: `Mehrgenerationenhausfrühstück ${offset}/${i}`, date: day(offset),
      startTime: `${String(8 + i).padStart(2, '0')}:00`, endTime: `${String(8 + i).padStart(2, '0')}:45`, ...more,
    });
    data.events = [
      ...Array.from({ length: 14 }, (_, i) => event(0, i)),
      event(1, 0, { cancelled: true }), event(1, 1, { soldOut: true }),
      ...[3, 4, 5, 6, 7, 8].map((offset) => event(offset, 0)),
    ];
    await route.fulfill({ response, json: data });
  });
});

const week = at('period', day(0));
const columns = (page) => page.locator('.day-group');
const cardsOf = (page, index) => columns(page).nth(index).locator('.event-card');
const more = (page) => page.locator('.day-more');
const tops = (page) => columns(page).evaluateAll((all) => all.map((column) => Math.round(column.getBoundingClientRect().top)));
const hasNoOverflow = (page) => page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth);
const inner = (page) => page.locator('.app-header__inner').evaluate((element) => {
  const { left, right } = element.getBoundingClientRect();
  return { left, right };
});

async function open(page, width, address = week) {
  await page.setViewportSize({ width, height: 800 });
  await page.goto(address);
  await expect(page.locator('.event-card').first()).toBeAttached();
}

for (const width of [1280, 1440, 1920]) {
  test(`at ${width}px seven days stand side by side, wider than the header`, async ({ page }) => {
    await open(page, width);
    await expect(columns(page)).toHaveCount(7);
    expect(new Set(await tops(page)).size).toBe(1);
    const header = await inner(page);
    const first = await columns(page).first().boundingBox();
    const last = await columns(page).last().boundingBox();
    expect(first.x).toBeLessThan(header.left);
    expect(last.x + last.width).toBeGreaterThan(header.right);
    expect(await hasNoOverflow(page)).toBe(true);
    // Neither do the words of a narrow card.
    expect(await page.locator('.event-card').evaluateAll((all) => all.every((card) => card.scrollWidth <= card.clientWidth))).toBe(true);
  });
}

test('below 80rem the week is a list of all events, and changes with the window', async ({ page }) => {
  await open(page, 1279);
  await expect(columns(page)).toHaveCount(6);
  await expect(cardsOf(page, 0)).toHaveCount(14);
  await expect(more(page)).toHaveCount(0);

  await page.setViewportSize({ width: 1280, height: 800 });
  await expect(columns(page)).toHaveCount(7);
  await page.setViewportSize({ width: 1279, height: 800 });
  await expect(columns(page)).toHaveCount(6);
  expect(await hasNoOverflow(page)).toBe(true);
});

test('a day without events keeps its column with a short text', async ({ page }) => {
  await open(page, 1280);
  await expect(columns(page).nth(2)).toContainText(t('list.emptyDay'));
  await expect(columns(page).nth(2).getByRole('heading', { level: 2 })).toBeVisible();
});

test('a narrow card shows time, title, place and the status', async ({ page }) => {
  await open(page, 1280);
  const [cancelled, soldOut] = [cardsOf(page, 1).nth(0), cardsOf(page, 1).nth(1)];
  await expect(cancelled.getByText(t('event.cancelled'))).toBeVisible();
  await expect(soldOut.getByText(t('event.soldOut'))).toBeVisible();
  await expect(soldOut.getByText('09:00')).toBeVisible();
  await expect(soldOut.locator('.event-card__meta > span').first()).toBeVisible();
  await expect(soldOut.locator('.category-label')).toBeHidden();
});

test('a full day leads to all its events, and back to the week', async ({ page }) => {
  await open(page, 1280);
  await expect(cardsOf(page, 0)).toHaveCount(10);
  await expect(more(page)).toHaveCount(1);
  await expect(more(page)).toContainText(t('list.moreOfDay', { count: 4 }));

  await more(page).focus();
  await page.keyboard.press('Enter');
  await expect(page.locator('.event-card')).toHaveCount(14);
  await expect(page).toHaveURL(at('events', day(0)));
  await expect(page.locator('.day-heading')).toBeFocused();

  await page.goBack();
  await expect(columns(page)).toHaveCount(7);
});

test('today leaves out what has ended first, and the week opens at the top', async ({ page }) => {
  await page.clock.setFixedTime(new Date(`${process.env.E2E_DATE}T12:10:00Z`)); // 13:10 or 14:10 in Berlin
  await open(page, 1280);
  await expect(cardsOf(page, 0)).toHaveCount(10);
  await expect(cardsOf(page, 0).last()).toContainText('21:00');
  await expect(columns(page).first()).toContainText(t('event.running'));
  expect(await page.evaluate(() => window.scrollY)).toBe(0);
});

test('every heading stays while the longest day scrolls', async ({ page }) => {
  await open(page, 1280);
  await cardsOf(page, 0).nth(7).evaluate((card) => card.scrollIntoView({ block: 'center' }));
  expect(await page.evaluate(() => window.scrollY)).toBeGreaterThan(200);
  const headings = await page.locator('.day-heading').evaluateAll((all) => all.map((heading) => Math.round(heading.getBoundingClientRect().top)));
  const toolbar = await page.locator('.toolbar').evaluate((element) => Math.round(element.getBoundingClientRect().bottom));
  for (const top of headings) expect(Math.abs(top - toolbar)).toBeLessThanOrEqual(1);
});

test('the Tab key goes through a day from top to bottom, then to the next day', async ({ page, browserName }) => {
  test.skip(browserName === 'webkit', 'Safari leaves out links with the Tab key by default');
  await open(page, 1280);
  await more(page).focus();
  await page.keyboard.press('Tab');
  await expect(cardsOf(page, 1).first()).toBeFocused();
  await page.keyboard.press('Tab');
  await page.keyboard.press('Tab');
  await expect(cardsOf(page, 1).nth(1)).toBeFocused();
});

test('up to three days stay as wide as the page and show all events', async ({ page }) => {
  await open(page, 1920, at('period', `${day(0)}/3`));
  await expect(columns(page)).toHaveCount(3);
  await expect(cardsOf(page, 0)).toHaveCount(14);
  expect(new Set(await tops(page)).size).toBe(1);
  const header = await inner(page);
  expect((await columns(page).first().boundingBox()).x).toBeGreaterThanOrEqual(header.left);
});

test('in a week the filters fold to their button and open in the sheet', async ({ page }) => {
  const sidebar = page.getByRole('complementary', { name: t('filter.label') });
  const sheet = page.getByRole('dialog', { name: t('filter.label') });
  const toggle = page.locator('#filterToggle');
  await open(page, 1280);
  await expect(sidebar).toBeHidden();
  await toggle.press('Enter');
  const category = sheet.getByRole('group', { name: t('backend.filter.categories') }).getByRole('button', { name: 'Markt', exact: true });
  await category.click();
  await expect(category).toHaveAttribute('aria-pressed', 'true');
  await expect(columns(page)).toHaveCount(7);
  await page.keyboard.press('Escape');
  await expect(toggle).toBeFocused();

  await page.getByRole('radio', { name: t('period.day'), exact: true }).check();
  await expect(sidebar).toBeVisible();
  await expect(toggle).toBeHidden();
  await expect(sidebar.getByRole('button', { name: 'Markt', exact: true })).toHaveAttribute('aria-pressed', 'true');
  expect(await hasNoOverflow(page)).toBe(true);
});

test('more than seven days and a search are a list', async ({ page }) => {
  await open(page, 1920, at('period', `${day(0)}/8`));
  await expect(columns(page)).toHaveCount(7); // the days with events
  await expect(columns(page).nth(2)).not.toContainText(t('list.emptyDay'));
  expect(new Set(await tops(page)).size).toBe(7);

  await page.goto(week);
  await page.getByRole('combobox', { name: t('backend.search.label') }).fill('frühstück 3/0');
  await expect(page.locator('.event-card')).toHaveCount(1);
  await expect(cardHeading(page, 'Mehrgenerationenhausfrühstück 3/0')).toBeVisible();
});
