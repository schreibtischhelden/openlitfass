// The embeddable list (OL_EMBED) with its parameters.
import { cardHeading, EMBED_PATH, EVENTS, expect, t, test } from './fixtures.js';

test('shows every event without a parameter', async ({ page }) => {
  await page.goto(EMBED_PATH);
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  await expect(cardHeading(page, EVENTS.sport)).toBeVisible();
  await expect(cardHeading(page, EVENTS.past)).toBeHidden();
});

test('"category" filters the list and the subscribe link', async ({ page }) => {
  await page.goto(`${EMBED_PATH}?category=Markt`);
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  await expect(cardHeading(page, EVENTS.sport)).toBeHidden();
  await expect(cardHeading(page, EVENTS.tomorrow)).toBeHidden();
  await expect(page.getByRole('link', { name: t('backend.embed.subscribeFiltered') })).toHaveAttribute('href', /^webcal:.*\.ics$/);
});

test('the former names of the parameters keep working', async ({ page }) => {
  await page.goto(`${EMBED_PATH}?kategorie=Markt&design=dunkel`);
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  await expect(cardHeading(page, EVENTS.sport)).toBeHidden();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
});

// 100 days after E2E_DATE, beyond the days of embed.html (prepare-instance.js).
const day = (offset) => new Date(Date.parse(process.env.E2E_DATE) + offset * 24 * 60 * 60 * 1000).toISOString().slice(0, 10);

test('"start" and "days" show a fixed span', async ({ page }) => {
  await page.goto(`${EMBED_PATH}?start=${day(1)}&days=1`);
  await expect(cardHeading(page, EVENTS.tomorrow)).toBeVisible();
  await expect(cardHeading(page, EVENTS.market)).toBeHidden();
  await expect(cardHeading(page, EVENTS.festival)).toHaveCount(0);
});

test('a span that has begun keeps its end', async ({ page }) => {
  await page.goto(`${EMBED_PATH}?start=${day(-1)}&days=2`);
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  await expect(cardHeading(page, EVENTS.tomorrow)).toBeHidden();
});

test('a span beyond the days of the page loads the later ones', async ({ page }) => {
  await page.goto(`${EMBED_PATH}?start=${day(99)}&days=3`);
  await expect(cardHeading(page, EVENTS.festival)).toBeVisible();
  await expect(page.locator('.event-card:visible')).toHaveCount(1);
  await expect(page.getByText(t('backend.embed.empty'))).toBeHidden();
});

test('without the later days the embed says so', async ({ page }) => {
  await page.route('**/embed-later.html', (route) => route.abort());
  await page.goto(`${EMBED_PATH}?start=${day(99)}&days=3`);
  await expect(page.getByRole('alert')).toContainText(t('common.loadError'));

  await page.unroute('**/embed-later.html');
  await page.getByRole('button', { name: t('common.retry') }).click();
  await expect(cardHeading(page, EVENTS.festival)).toBeVisible();
  await expect(page.getByRole('alert')).toBeHidden();
  await expect(page.getByRole('main')).toBeFocused();
});

// Around midnight the device's day differs from the instance's (Berlin);
// "today" is the instance's.
const around = [
  // 00:30 or 01:30 in Berlin, the evening before in New York.
  { timezoneId: 'America/New_York', time: '23:30:00', dayBefore: true },
  // 22:30 or 23:30 in Berlin, already the next morning in Auckland.
  { timezoneId: 'Pacific/Auckland', time: '21:30:00', dayBefore: false },
];

for (const { timezoneId, time, dayBefore } of around) {
  test.describe(`a device in ${timezoneId}`, () => {
    test.use({ timezoneId });

    test('"days=1" shows today of the instance', async ({ page }) => {
      const now = new Date(`${process.env.E2E_DATE}T${time}Z`);
      if (dayBefore) now.setUTCDate(now.getUTCDate() - 1);
      await page.clock.setFixedTime(now);
      await page.goto(`${EMBED_PATH}?days=1`);
      await expect(cardHeading(page, EVENTS.market)).toBeVisible();
      await expect(cardHeading(page, EVENTS.sport)).toBeVisible();
      await expect(cardHeading(page, EVENTS.tomorrow)).toBeHidden();
    });
  });
}
