import { at, EVENTS_PATH, expect, t, test } from './fixtures.js';

const tomorrow = () => new Date(Date.parse(process.env.E2E_DATE) + 24 * 60 * 60 * 1000).toISOString().slice(0, 10);

test('the focused date box has a visible outline', async ({ page }) => {
  await page.goto(EVENTS_PATH);
  const label = page.locator('.date-box');
  await expect(label).toHaveCSS('outline-style', 'none');

  await page.getByLabel(t('period.pickDate')).focus();
  await expect(label).toHaveCSS('outline-style', 'solid');
});

test('the count is a status for screen readers only, also on another day', async ({ page }) => {
  await page.goto(at('events', tomorrow()));
  const status = page.locator('#resultCount');
  await expect(status).toHaveText(`${t('list.eventCount', { count: 2 })} · ${t('list.cancelledCount', { count: 1 })}`);
  await expect(status).toHaveRole('status');
  await expect(status).toHaveCSS('width', '1px');
  await expect(status.getByRole('button')).toHaveCount(0);
});

test('a search without matches is announced', async ({ page }) => {
  await page.goto(EVENTS_PATH);
  const status = page.locator('#resultCount');
  await expect(status).toHaveText(t('list.eventCount', { count: 2 }));

  await page.getByRole('combobox', { name: t('backend.search.label') }).fill('gibtesnicht');

  // The count is in the visible heading, the hidden status has the message.
  await expect(page.getByRole('status').filter({ hasText: t('search.allDays') })).toHaveText(`${t('search.empty', { query: 'gibtesnicht' })} · ${t('search.allDays')}`);
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(t('search.hits', { count: 0, query: 'gibtesnicht' }));
  await expect(status).toHaveCSS('width', '1px');
});
