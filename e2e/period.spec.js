// The period in the date bar: one of day, weekend and a period from one date
// to another.
import AxeBuilder from '@axe-core/playwright';
import { cardHeading, EVENTS, expect, language, test, t } from './fixtures.js';

const DAY_MS = 24 * 60 * 60 * 1000;
const day = (offset) => new Date(Date.parse(process.env.E2E_DATE) + offset * DAY_MS).toISOString().slice(0, 10);
const choice = (page, name) => page.getByRole('group', { name: t('period.label'), exact: true }).getByRole('radio', { name, exact: true });
const period = (page) => choice(page, t('period.label'));
const from = (page) => page.getByLabel(t('period.from'), { exact: true });
const until = (page) => page.getByLabel(t('period.until'), { exact: true });
const hash = (page) => new URL(page.url()).hash;

// Example events on the days 0 (two), 1 (two), 3, 4, 5, 6, 7 and 8 after E2E_DATE.
const cards = (page) => page.locator('.event-card');

test('the period is a single choice, also with the arrow keys', async ({ page }) => {
  await page.goto('/');
  await expect(choice(page, t('period.day'))).toBeChecked();
  await expect(from(page)).toBeHidden();

  await period(page).check();
  await expect(choice(page, t('period.day'))).not.toBeChecked();
  await expect(from(page)).toHaveValue(day(0));
  await expect(until(page)).toHaveValue(day(6));
  await expect(cardHeading(page, EVENTS.tomorrow)).toBeVisible();
  await expect(cards(page)).toHaveCount(8);
  expect(hash(page)).toBe(`#woche/${day(0)}`);

  await period(page).press('ArrowLeft');
  await expect(choice(page, t('period.weekend'))).toBeChecked();
  await expect(choice(page, t('period.weekend'))).toBeFocused();
  await expect(from(page)).toBeHidden();
  expect(hash(page)).toMatch(/^#wochenende\//);
});

test('the two dates set the period, and the arrows move by its length', async ({ page }) => {
  await page.goto('/');
  await period(page).check();
  await until(page).fill(day(1));
  await expect(cards(page)).toHaveCount(4);
  expect(hash(page)).toBe(`#zeitraum/${day(0)}/2`);

  await page.getByRole('button', { name: t('period.later') }).click();
  expect(hash(page)).toBe(`#zeitraum/${day(2)}/2`);
  await expect(from(page)).toHaveValue(day(2));
  await expect(until(page)).toHaveValue(day(3));
  await expect(cards(page)).toHaveCount(1);

  await from(page).fill(day(3));
  await expect(until(page)).toHaveValue(day(3));
  expect(hash(page)).toBe(`#zeitraum/${day(3)}/1`);

  // After the last day: that one moves along.
  await from(page).fill(day(4));
  await expect(until(page)).toHaveValue(day(4));
});

test('a date that does not fit is corrected when the field is left', async ({ page }) => {
  await page.goto(`/#zeitraum/${day(3)}/3`);
  await until(page).fill(day(1));
  await until(page).blur();
  await expect(until(page)).toHaveValue(day(3));

  await until(page).fill(day(100));
  await until(page).press('Enter');
  await expect(until(page)).toHaveValue(day(62));

  await until(page).fill('');
  await until(page).blur();
  await expect(until(page)).toHaveValue(day(62));
});

test('the period comes back as it was chosen', async ({ page }) => {
  await page.goto('/');
  await period(page).check();
  await from(page).fill(day(3));
  await choice(page, t('period.day')).check();
  await period(page).check();
  await expect(from(page)).toHaveValue(day(3));
  await expect(until(page)).toHaveValue(day(6));
});

test('a link with start and length opens that span', async ({ page }) => {
  await page.goto(`/#zeitraum/${day(3)}/3`);
  await expect(period(page)).toBeChecked();
  await expect(from(page)).toHaveValue(day(3));
  await expect(until(page)).toHaveValue(day(5));
  await expect(cards(page)).toHaveCount(3);
});

test('a span that has begun shows the days that are left', async ({ page }) => {
  await page.goto(`/#zeitraum/${day(-1)}/3`);
  await expect(cardHeading(page, EVENTS.past)).toBeHidden();
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  await expect(from(page)).toHaveValue(day(0));
  await expect(until(page)).toHaveValue(day(1));
  await expect(cards(page)).toHaveCount(4);
});

test('a search covers all days, so the period cannot be chosen', async ({ page }) => {
  await page.goto(`/#woche/${day(0)}`);
  await page.getByRole('combobox', { name: t('backend.search.label') }).fill('pflanzentausch');
  await expect(cardHeading(page, EVENTS.tomorrow)).toBeVisible();
  await expect(period(page)).toBeDisabled();
  await expect(from(page)).toBeDisabled();
});

for (const width of [320, 375, 768, 1280]) {
  test(`the date bar fits into ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 700 });
    await page.goto(`/#zeitraum/${day(0)}/60`);
    await expect(from(page)).toBeVisible();
    const [first, second, fields, choices] = await page.locator('#dateNav').evaluate((bar) =>
      ['.date-nav__row', '.period', '.period-range', '.period-switch'].map((part) => bar.querySelector(part).getBoundingClientRect().toJSON()));
    if (width < 768) {
      expect(second.top).toBeGreaterThanOrEqual(first.bottom);
      expect(fields.top).toBeGreaterThanOrEqual(choices.bottom);
    }
    expect(fields.right).toBeLessThanOrEqual(width);
    expect(await page.locator('#dateNav').evaluate((bar) =>
      [bar, ...bar.querySelectorAll('.date-nav__row, .period, .period-switch, .period-range, .period-range__field')]
        .every((e) => e.scrollWidth <= e.clientWidth + 1))).toBe(true);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
  });
}

// axe.spec.js has the views; here the date fields of a period, on one engine
// and in one language as there.
for (const width of [320, 1280]) {
  test(`the date bar with a period is accessible at ${width}px`, async ({ page, browserName }) => {
    test.skip(browserName !== 'chromium' || language !== 'de', 'the markup is the same');
    await page.setViewportSize({ width, height: 700 });
    await page.goto(`/#woche/${day(0)}`);
    await expect(from(page)).toBeVisible();
    for (const colorScheme of ['light', 'dark']) {
      await page.emulateMedia({ colorScheme, reducedMotion: 'reduce' });
      const { violations } = await new AxeBuilder({ page }).include('#dateNav')
        .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa']).analyze();
      expect(violations.map(({ id, nodes }) => `${colorScheme}: ${id}: ${nodes.map((n) => n.target.join(' ')).join(', ')}`)).toEqual([]);
    }
  });
}
