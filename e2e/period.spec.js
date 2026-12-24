// The period in the date bar: one of day, weekend and a number of days.
import { cardHeading, EVENTS, expect, test, t } from './fixtures.js';

const DAY_MS = 24 * 60 * 60 * 1000;
const day = (offset) => new Date(Date.parse(process.env.E2E_DATE) + offset * DAY_MS).toISOString().slice(0, 10);
const choice = (page, name) => page.getByRole('group', { name: t('period.label'), exact: true }).getByRole('radio', { name, exact: true });
const days = (count) => t('period.days', { count });
const length = (page) => page.getByRole('spinbutton', { name: t('period.length') });
const hash = (page) => new URL(page.url()).hash;

// Example events on the days 0 (two), 1 (two), 3, 4, 5, 6, 7 and 8 after E2E_DATE.
const cards = (page) => page.locator('.event-card');

test('the period is a single choice, also with the arrow keys', async ({ page }) => {
  await page.goto('/');
  await expect(choice(page, t('period.day'))).toBeChecked();
  await expect(length(page)).toBeHidden();

  await choice(page, days(7)).check();
  await expect(choice(page, t('period.day'))).not.toBeChecked();
  await expect(cardHeading(page, EVENTS.tomorrow)).toBeVisible();
  await expect(cards(page)).toHaveCount(8);
  expect(hash(page)).toBe(`#woche/${day(0)}`);

  await choice(page, days(7)).press('ArrowLeft');
  await expect(choice(page, t('period.weekend'))).toBeChecked();
  await expect(choice(page, t('period.weekend'))).toBeFocused();
  expect(hash(page)).toMatch(/^#wochenende\//);
});

test('the length sets a free period, and the arrows move by it', async ({ page }) => {
  await page.goto('/');
  await choice(page, days(7)).check();
  await length(page).fill('2');
  await length(page).press('Enter');
  await expect(choice(page, days(2))).toBeChecked();
  await expect(cards(page)).toHaveCount(4);
  expect(hash(page)).toBe(`#zeitraum/${day(0)}/2`);

  await page.getByRole('button', { name: t('period.later') }).click();
  expect(hash(page)).toBe(`#zeitraum/${day(2)}/2`);
  await expect(cards(page)).toHaveCount(1);

  // Too long, then empty.
  await length(page).fill('999');
  await length(page).press('Enter');
  await expect(length(page)).toHaveValue('60');
  await length(page).fill('');
  await length(page).press('Enter');
  await expect(length(page)).toHaveValue('60');

  await choice(page, t('period.day')).check();
  await expect(choice(page, days(7))).not.toBeChecked();
});

test('a link with start and length opens that span', async ({ page }) => {
  await page.goto(`/#zeitraum/${day(3)}/3`);
  await expect(choice(page, days(3))).toBeChecked();
  await expect(length(page)).toHaveValue('3');
  await expect(cards(page)).toHaveCount(3);
});

test('a span that has begun shows the days that are left', async ({ page }) => {
  await page.goto(`/#zeitraum/${day(-1)}/3`);
  await expect(cardHeading(page, EVENTS.past)).toBeHidden();
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  await expect(cards(page)).toHaveCount(4);
});

test('a search covers all days, so the period cannot be chosen', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('combobox', { name: t('backend.search.label') }).fill('pflanzentausch');
  await expect(cardHeading(page, EVENTS.tomorrow)).toBeVisible();
  await expect(choice(page, days(7))).toBeDisabled();
});

for (const width of [320, 768, 1280]) {
  test(`the date bar fits into ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 700 });
    await page.goto(`/#zeitraum/${day(0)}/60`);
    await expect(length(page)).toBeVisible();
    const [first, second] = await page.locator('#dateNav').evaluate((bar) =>
      [bar.querySelector('.date-nav__row'), bar.querySelector('.period')].map((row) => row.getBoundingClientRect().toJSON()));
    if (width < 768) expect(second.top).toBeGreaterThanOrEqual(first.bottom);
    else expect(second.left).toBeGreaterThanOrEqual(first.right);
    expect(second.right).toBeLessThanOrEqual(width);
    expect(await page.locator('#dateNav').evaluate((bar) =>
      [bar, ...bar.querySelectorAll('.date-nav__row, .period, .period-switch')].every((e) => e.scrollWidth <= e.clientWidth + 1))).toBe(true);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
  });
}
