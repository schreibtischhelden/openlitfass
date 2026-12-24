// The embeddable list (OL_EMBED) with its "kategorie" parameter.
import { cardHeading, EVENTS, expect, test, t } from './fixtures.js';

test('shows every event without a parameter', async ({ page }) => {
  await page.goto('/embed.html');
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  await expect(cardHeading(page, EVENTS.sport)).toBeVisible();
  await expect(cardHeading(page, EVENTS.past)).toBeHidden();
});

test('"kategorie" filters the list and the subscribe link', async ({ page }) => {
  await page.goto('/embed.html?kategorie=Markt');
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  await expect(cardHeading(page, EVENTS.sport)).toBeHidden();
  await expect(cardHeading(page, EVENTS.tomorrow)).toBeHidden();
  await expect(page.getByRole('link', { name: t('backend.embed.subscribeFiltered') })).toHaveAttribute('href', /^webcal:.*\.ics$/);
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

    test('"tage=1" shows today of the instance', async ({ page }) => {
      const now = new Date(`${process.env.E2E_DATE}T${time}Z`);
      if (dayBefore) now.setUTCDate(now.getUTCDate() - 1);
      await page.clock.setFixedTime(now);
      await page.goto('/embed.html?tage=1');
      await expect(cardHeading(page, EVENTS.market)).toBeVisible();
      await expect(cardHeading(page, EVENTS.sport)).toBeVisible();
      await expect(cardHeading(page, EVENTS.tomorrow)).toBeHidden();
    });
  });
}
