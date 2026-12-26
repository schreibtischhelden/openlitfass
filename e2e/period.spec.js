// The period in the date bar: one of day, weekend and a period from one date
// to another.
import AxeBuilder from '@axe-core/playwright';
import { at, cardHeading, EVENTS, EVENTS_PATH, expect, language, pathOf, t, test } from './fixtures.js';

const DAY_MS = 24 * 60 * 60 * 1000;
const day = (offset) => new Date(Date.parse(process.env.E2E_DATE) + offset * DAY_MS).toISOString().slice(0, 10);
const choice = (page, name) => page.getByRole('group', { name: t('period.label'), exact: true }).getByRole('radio', { name, exact: true });
const period = (page) => choice(page, t('period.label'));
const from = (page) => page.getByLabel(t('period.from'), { exact: true });
const single = (page) => page.getByLabel(t('period.pickDate'), { exact: true });
const until = (page) => page.getByLabel(t('period.until'), { exact: true });
const address = (page) => { const { pathname, hash } = new URL(page.url()); return pathname + hash; };

// Example events on the days 0 (two), 1 (two), 3, 4, 5, 6, 7 and 8 after E2E_DATE.
const cards = (page) => page.locator('.event-card');

test('the period is a single choice, also with the arrow keys', async ({ page }) => {
  await page.goto(EVENTS_PATH);
  await expect(choice(page, t('period.day'))).toBeChecked();
  await expect(single(page)).toHaveValue(day(0));
  await expect(until(page)).toBeHidden();

  await period(page).check();
  await expect(choice(page, t('period.day'))).not.toBeChecked();
  await expect(from(page)).toHaveValue(day(0));
  await expect(until(page)).toHaveValue(day(6));
  await expect(cardHeading(page, EVENTS.tomorrow)).toBeVisible();
  await expect(cards(page)).toHaveCount(8);
  expect(address(page)).toBe(at('period', day(0)));

  await period(page).press('ArrowLeft');
  await expect(choice(page, t('period.weekend'))).toBeChecked();
  await expect(choice(page, t('period.weekend'))).toBeFocused();
  expect(address(page)).toContain(`${pathOf('weekend')}#`);
});

test('the two dates set the period, and the arrows move by its length', async ({ page }) => {
  await page.goto(EVENTS_PATH);
  await period(page).check();
  await until(page).fill(day(1));
  await expect(cards(page)).toHaveCount(4);
  expect(address(page)).toBe(at('period', `${day(0)}/2`));

  await page.getByRole('button', { name: t('period.later') }).click();
  expect(address(page)).toBe(at('period', `${day(2)}/2`));
  await expect(from(page)).toHaveValue(day(2));
  await expect(until(page)).toHaveValue(day(3));
  await expect(cards(page)).toHaveCount(1);

  await from(page).fill(day(3));
  await expect(until(page)).toHaveValue(day(3));
  expect(address(page)).toBe(at('period', `${day(3)}/1`));

  // After the last day: that one moves along.
  await from(page).fill(day(4));
  await expect(until(page)).toHaveValue(day(4));
});

test('a typed date that does not fit is corrected when the field is left', async ({ page, browserName }) => {
  // Month, day, year: the order of the parts in the headless browser. The other
  // engines take keys differently.
  test.skip(browserName !== 'chromium', 'types into the parts of the field');
  await page.goto(at('period', `${day(3)}/3`));
  const [year, month, date] = day(1).split('-');
  await until(page).focus();
  await until(page).pressSequentially(`${month}${date}${year}`);
  await expect(until(page)).toHaveValue(day(1));
  expect(address(page)).toBe(at('period', `${day(3)}/3`));
  await until(page).press('Enter');
  await expect(until(page)).toHaveValue(day(3));
  expect(address(page)).toBe(at('period', `${day(3)}/1`));
});

test('a date chosen in the picker counts at once, at most 60 days', async ({ page }) => {
  await page.goto(at('period', `${day(3)}/3`));
  await until(page).fill(day(100));
  await expect(until(page)).toHaveValue(day(62));
  await until(page).fill('');
  await until(page).blur();
  await expect(until(page)).toHaveValue(day(62));
});

test('a day has one date field', async ({ page }) => {
  await page.goto(EVENTS_PATH);
  await single(page).fill(day(3));
  expect(address(page)).toBe(at('events', day(3)));
  await expect(cards(page)).toHaveCount(1);
});

test('a date of a weekend jumps to that weekend', async ({ page }) => {
  await page.goto(EVENTS_PATH);
  await choice(page, t('period.weekend')).check();
  const weekday = new Date(day(10)).getUTCDay();
  const saturday = 10 + (weekday === 0 ? -1 : 6 - weekday);
  await until(page).fill(day(10));
  await expect(from(page)).toHaveValue(day(saturday));
  await expect(until(page)).toHaveValue(day(saturday + 1));
  expect(address(page)).toBe(at('weekend', day(saturday)));
});

test('the period comes back as it was chosen', async ({ page }) => {
  await page.goto(EVENTS_PATH);
  await period(page).check();
  await from(page).fill(day(3));
  await choice(page, t('period.day')).check();
  await period(page).check();
  await expect(from(page)).toHaveValue(day(3));
  await expect(until(page)).toHaveValue(day(6));
});

test('a link with start and length opens that span', async ({ page }) => {
  await page.goto(at('period', `${day(3)}/3`));
  await expect(period(page)).toBeChecked();
  await expect(from(page)).toHaveValue(day(3));
  await expect(until(page)).toHaveValue(day(5));
  await expect(cards(page)).toHaveCount(3);
});

test('a span that has begun shows the days that are left', async ({ page }) => {
  await page.goto(at('period', `${day(-1)}/3`));
  await expect(cardHeading(page, EVENTS.past)).toBeHidden();
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  await expect(from(page)).toHaveValue(day(0));
  await expect(until(page)).toHaveValue(day(1));
  await expect(cards(page)).toHaveCount(4);
});

test('a search covers all days, so the period cannot be chosen', async ({ page }) => {
  await page.goto(at('period', day(0)));
  await page.getByRole('combobox', { name: t('backend.search.label') }).fill('pflanzentausch');
  await expect(cardHeading(page, EVENTS.tomorrow)).toBeVisible();
  await expect(period(page)).toBeDisabled();
  await expect(from(page)).toBeHidden();
  await expect(page.locator('#dateText')).toHaveText(t('period.allDates'));
});

for (const width of [320, 375, 768, 1280]) {
  test(`the date bar fits into ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 700 });
    await page.goto(at('period', `${day(0)}/60`));
    await expect(from(page)).toBeVisible();
    const [back, box, choices, dates] = await page.locator('#dateNav').evaluate((bar) =>
      ['[data-step="-1"]', '.date-box', '.period', '#periodTo'].map((part) => bar.querySelector(part).getBoundingClientRect().toJSON()));
    if (width < 704) expect(box.top).toBeGreaterThanOrEqual(back.bottom);
    else expect(box.left).toBeGreaterThanOrEqual(back.right);
    if (width < 768) expect(choices.top).toBeGreaterThanOrEqual(box.bottom);
    expect(dates.right).toBeLessThanOrEqual(box.right);
    expect(await page.locator('#dateNav').evaluate((bar) =>
      [bar, ...bar.querySelectorAll('.date-nav__row, .date-box, .period, .period-switch')]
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
    await page.goto(at('period', day(0)));
    await expect(from(page)).toBeVisible();
    for (const colorScheme of ['light', 'dark']) {
      await page.emulateMedia({ colorScheme, reducedMotion: 'reduce' });
      const { violations } = await new AxeBuilder({ page }).include('#dateNav')
        .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa']).analyze();
      expect(violations.map(({ id, nodes }) => `${colorScheme}: ${id}: ${nodes.map((n) => n.target.join(' ')).join(', ')}`)).toEqual([]);
    }
  });
}
