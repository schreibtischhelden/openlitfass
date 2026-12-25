// The frame of the app at the widths where it changes: header, navigation,
// date bar and what stays in sight while scrolling.
import { expect, test, t } from './fixtures.js';

// The service worker would answer before the route below.
test.use({ serviceWorkers: 'block' });

// A day long enough to scroll: an event every half hour from 8:00 on, each
// 40 minutes long, and one event on the day after.
test.beforeEach(async ({ page }) => {
  await page.route('**/data/events.json', async (route) => {
    const response = await route.fetch();
    const data = await response.json();
    const time = (minutes) => `${String(Math.floor(minutes / 60)).padStart(2, '0')}:${String(minutes % 60).padStart(2, '0')}`;
    const model = data.events.find((event) => event.date === process.env.E2E_DATE);
    data.events = Array.from({ length: 28 }, (_, i) => ({
      ...model, id: `event-${i}`, title: `Termin ${i}`, startTime: time(480 + 30 * i), endTime: time(520 + 30 * i),
    }));
    const tomorrow = new Date(Date.parse(process.env.E2E_DATE) + 24 * 60 * 60 * 1000).toISOString().slice(0, 10);
    data.events.push({ ...model, id: 'later', title: 'Spaziergang', date: tomorrow });
    await route.fulfill({ response, json: data });
  });
});

const navigation = (page) => page.getByRole('navigation', { name: t('backend.nav.label') });
const lens = (page) => page.getByRole('button', { name: t('backend.search.open') });
const search = (page) => page.getByRole('combobox', { name: t('backend.search.label') });
const position = (page, selector) => page.locator(selector).evaluate((element) => getComputedStyle(element).position);
const edges = (page, selector) => page.locator(selector).first().evaluate((element) => {
  const { left, right } = element.getBoundingClientRect();
  const { paddingLeft, paddingRight } = getComputedStyle(element);
  return [left + parseFloat(paddingLeft), right - parseFloat(paddingRight)].map(Math.round);
});

async function open(page, width, height, address = '/') {
  await page.setViewportSize({ width, height });
  await page.goto(address);
  await expect(page.locator('.event-card').nth(20)).toBeAttached();
  await expect(page.locator('#filterToggle')).toBeAttached();
}

for (const width of [375, 768, 1024, 1280]) {
  test(`header, date bar and list share their edges at ${width}px`, async ({ page }) => {
    await open(page, width, 800);
    const header = await edges(page, '.app-header__inner');
    expect(await edges(page, '.date-nav')).toEqual(header);
    const [left, right] = await edges(page, '.content');
    // From 64rem on the filters are at the left edge, the list next to them.
    const [start] = width < 1024 ? [left] : await edges(page, '.filter-sidebar');
    expect([start, right]).toEqual(header);
  });
}

for (const address of ['/', '/#orte', '/#gemerkt', '/#ueber']) {
  test(`${address} fits into 320px`, async ({ page }) => {
    await page.setViewportSize({ width: 320, height: 640 });
    await page.goto(address);
    await expect(page.locator('#siteFooter a').first()).toBeAttached();
    await lens(page).click();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
  });
}

test('from 48rem on the search field and the navigation are in the sticky header', async ({ page }) => {
  await open(page, 768, 800);
  await expect(search(page)).toBeVisible();
  await expect(lens(page)).toBeHidden();
  await page.evaluate(() => window.scrollTo(0, 1200));
  await expect(navigation(page)).toBeInViewport();
  await expect(search(page)).toBeInViewport();
  expect(await navigation(page).evaluate((nav) => nav.getBoundingClientRect().bottom)).toBeLessThan(120);
});

test('on a phone the lens opens the search and closes it again', async ({ page }) => {
  await open(page, 375, 700);
  await expect(search(page)).toBeHidden();
  await lens(page).click();
  await expect(search(page)).toBeFocused();
  await expect(lens(page)).toHaveAttribute('aria-expanded', 'true');
  await search(page).fill('termin 27');
  await expect(page.locator('.event-card')).toHaveCount(1);

  await lens(page).click();
  await expect(search(page)).toBeHidden();
  await expect(page.locator('.event-card')).toHaveCount(28);
});

test('on a phone the header scrolls away, the date bar and the day stay', async ({ page }) => {
  await open(page, 375, 700);
  await page.evaluate(() => window.scrollTo(0, 1200));
  await expect(page.locator('.app-header__inner')).not.toBeInViewport();
  const top = (selector) => page.locator(selector).first().evaluate((element) => Math.round(element.getBoundingClientRect().top));
  await expect.poll(() => top('.toolbar')).toBe(0);
  const toolbar = await page.locator('.toolbar').evaluate((element) => element.offsetHeight);
  expect(Math.abs(await top('.day-heading') - toolbar)).toBeLessThanOrEqual(1);
});

test('the navigation of a phone leaves while scrolling down and comes back', async ({ page }) => {
  await open(page, 375, 700);
  // Waits for the event: WebKit makes one of two quick movements.
  const scrollTo = (y) => page.evaluate((top) => new Promise((resolve) => {
    window.addEventListener('scroll', resolve, { once: true });
    window.scrollTo(0, top);
  }).then(() => {}), y);
  await expect(navigation(page)).toBeInViewport();
  await scrollTo(600);
  await expect(navigation(page)).not.toBeInViewport();
  await scrollTo(500);
  await expect(navigation(page)).toBeInViewport();
  await scrollTo(900);
  await expect(navigation(page)).not.toBeInViewport();
  await scrollTo(100_000);
  await expect(navigation(page)).toBeInViewport();

  await scrollTo(600);
  await scrollTo(900);
  await expect(navigation(page)).not.toBeInViewport();
  // With the keyboard: the skip link leads there, wherever the page is.
  await page.getByRole('link', { name: t('backend.skipLinkNavigation') }).press('Enter');
  await expect(navigation(page).getByRole('link', { name: t('list.heading') })).toBeFocused();
  await expect(navigation(page)).toBeInViewport({ ratio: 1 });
});

test('with reduced motion the navigation moves without a transition', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await open(page, 375, 700);
  await expect(navigation(page)).toHaveCSS('transition-duration', '0s');
});

for (const [width, height] of [[640, 400], [844, 390]]) {
  test(`in a window of ${width}×${height} nothing sticks`, async ({ page }) => {
    await open(page, width, height);
    for (const selector of ['.app-header', '.app-nav', '.toolbar', '.day-heading']) {
      expect(['static', 'relative'], selector).toContain(await position(page, selector));
    }
    await expect(navigation(page)).toBeInViewport();
  });
}

test('the list opens at the current time, running events above it are marked', async ({ page }) => {
  await page.clock.setFixedTime(new Date(`${process.env.E2E_DATE}T12:10:00Z`)); // 13:10 or 14:10 in Berlin
  await open(page, 375, 700);
  const cards = page.locator('.event-card');
  const next = await cards.evaluateAll((all) => {
    const covered = document.querySelector('.day-heading').getBoundingClientRect().bottom;
    return all.findIndex((card) => card.getBoundingClientRect().top >= covered);
  });
  await expect(cards.nth(next)).not.toHaveClass(/running|ended/);
  await expect(cards.nth(next - 1)).toContainText(t('event.running'));
  await expect(navigation(page)).toBeInViewport();
});

test('a focused card is not hidden below the date bar', async ({ page }) => {
  await open(page, 375, 700);
  await page.locator('.event-card').nth(20).focus();
  await page.locator('.event-card').nth(8).focus();
  const covered = await page.locator('.day-heading').evaluate((heading) => heading.getBoundingClientRect().bottom);
  expect(await page.locator('.event-card').nth(8).evaluate((card) => card.getBoundingClientRect().top)).toBeGreaterThanOrEqual(covered - 1);
});

test('the days stand in columns from 80rem on only, wider than the header, next to the filters', async ({ page }) => {
  await open(page, 1279, 800, `/#woche/${process.env.E2E_DATE}`);
  const groups = page.locator('#eventGroups');
  await expect(groups).not.toHaveClass(/is-columns/);
  await page.setViewportSize({ width: 1440, height: 800 });
  await expect(groups).toHaveClass(/is-columns/);
  const [left, right] = await edges(page, '#eventGroups');
  const [, headerRight] = await edges(page, '.app-header__inner');
  expect(left).toBe((await edges(page, '.content'))[0]);
  expect(right).toBeGreaterThan(headerRight);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
});
