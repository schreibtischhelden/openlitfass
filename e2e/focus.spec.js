// Keyboard focus, page title and status messages (WCAG 2.4.1, 2.4.2, 2.4.3,
// 2.5.2, 4.1.3).
import { card, cardHeading, EVENTS, expect, test, t, EVENTS_PATH } from './fixtures.js';

const SITE = 'example.events';
const navigation = (page) => page.getByRole('navigation', { name: t('backend.nav.label') });
const star = (page, title) => page.getByRole('button', { name: `${t('event.save')}: ${title}` });

// Moves the clock and has the app look at it, as every minute.
async function setTime(page, time) {
  await page.clock.setFixedTime(new Date(`${process.env.E2E_DATE}T${time}:00Z`));
  await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
}

test('each view has its title, and the focus moves to its heading', async ({ page }) => {
  await page.goto('/');
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  const start = await page.title();
  await expect(page.locator('body')).toBeFocused();

  const views = [
    { link: t('place.heading'), heading: `${t('place.heading')} (3)`, title: `${t('place.heading')} – ${SITE}` },
    { link: new RegExp(t('list.savedHeading')), heading: t('list.savedHeading'), title: `${t('list.savedHeading')} – ${SITE}` },
    { link: t('about.label'), heading: SITE, title: `${t('about.label')} – ${SITE}` },
    { link: t('list.heading'), heading: /^\p{L}+: .*\d/u, title: start },
  ];
  for (const { link, heading, title } of views) {
    const item = navigation(page).getByRole('link', { name: link });
    await item.press('Enter');
    await expect(page.getByRole('heading', { level: 1, name: heading, exact: true })).toBeFocused();
    await expect(page).toHaveTitle(title);
    await expect(item).toHaveAttribute('aria-current', 'page');
    await expect(navigation(page).locator('[aria-current]')).toHaveCount(1);
  }
});

test('"Zurück" returns the focus to the event it came from', async ({ page }) => {
  await page.goto('/');
  await card(page, EVENTS.sport).press('Enter');
  await expect(page.getByRole('heading', { level: 1, name: EVENTS.sport })).toBeFocused();
  await expect(page).toHaveTitle(new RegExp(`^${EVENTS.sport} – .+ – ${SITE}$`));

  await page.getByRole('button', { name: t('event.back'), exact: true }).press('Enter');
  await expect(card(page, EVENTS.sport)).toBeFocused();
});

test('typing in the search of another view leads to the list and keeps the focus', async ({ page }) => {
  await page.goto('/#ueber');
  await expect(page.getByRole('heading', { level: 1, name: SITE })).toBeVisible();
  const search = page.getByRole('combobox', { name: t('backend.search.label') });
  await search.pressSequentially('flohmarkt');
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  await expect(cardHeading(page, EVENTS.sport)).toBeHidden();
  await expect(search).toBeFocused();
  await expect(search).toHaveValue('flohmarkt');
});

test('the skip link leads to the content and keeps the view', async ({ page }) => {
  await page.goto('/#ueber');
  await expect(page.getByRole('heading', { level: 1, name: SITE })).toBeVisible();
  const skip = page.getByRole('link', { name: t('backend.skipLink') });
  await expect(skip).not.toBeInViewport();
  await skip.focus();
  await expect(skip).toBeInViewport();
  await skip.press('Enter');

  await expect(page.getByRole('main')).toBeFocused();
  await expect(page).toHaveURL(/#ueber$/);
  await expect(page.getByRole('heading', { level: 1, name: SITE })).toBeVisible();
});

test('the second skip link leads to the navigation, which comes before the content', async ({ page }) => {
  await page.goto('/#ueber');
  await expect(page.getByRole('heading', { level: 1, name: SITE })).toBeVisible();
  await page.getByRole('link', { name: t('backend.skipLinkNavigation') }).press('Enter');
  await expect(navigation(page).getByRole('link', { name: t('list.heading') })).toBeFocused();
  await expect(page).toHaveURL(/#ueber$/);
  expect(await page.evaluate(() => Boolean(document.querySelector('nav').compareDocumentPosition(document.querySelector('main')) & Node.DOCUMENT_POSITION_FOLLOWING))).toBe(true);
});

test('the skip link works on a static page', async ({ page }) => {
  await page.goto(EVENTS_PATH);
  await page.getByRole('link', { name: t('backend.skipLink') }).press('Enter');
  await expect(page.getByRole('main')).toBeFocused();
});

test('a star keeps the focus in the event view', async ({ page }) => {
  await page.goto('/');
  await card(page, EVENTS.market).click();
  await page.getByRole('button', { name: t('event.save'), exact: true }).press('Enter');

  const saved = page.getByRole('button', { name: t('event.unsave'), exact: true });
  await expect(saved).toBeFocused();
  await expect(saved).toHaveAttribute('aria-pressed', 'true');
});

test('a type chip and a star keep the focus in the places', async ({ page }) => {
  await page.goto('/#orte');
  const chips = page.getByRole('group', { name: t('place.heading') }).getByRole('button');
  await expect(chips.first()).toHaveAttribute('aria-pressed', 'true');
  await chips.nth(1).press('Enter');
  await expect(chips.nth(1)).toBeFocused();
  await expect(chips.nth(1)).toHaveAttribute('aria-pressed', 'true');
  await expect(chips.first()).toHaveAttribute('aria-pressed', 'false');
  await chips.first().click();

  await page.getByRole('link', { name: 'Marktplatz' }).press('Enter');
  await expect(page.getByRole('heading', { level: 1, name: 'Marktplatz' })).toBeFocused();
  await expect(page).toHaveTitle(`Marktplatz – ${SITE}`);
  const placeStar = page.locator('.place-events').getByRole('button').first();
  await placeStar.press('Enter');
  await expect(placeStar).toBeFocused();
  await expect(placeStar).toHaveAttribute('aria-pressed', 'true');

  await page.getByRole('button', { name: t('place.all') }).press('Enter');
  // Going back takes a moment, and the event cards of the place name it, too.
  await expect(page.locator('.place-card', { hasText: 'Marktplatz' })).toBeFocused();
});

test('the time status changes without drawing the list again', async ({ page }) => {
  await page.goto('/');
  const focused = card(page, EVENTS.market);
  await focused.focus();
  await expect(focused).not.toContainText(t('event.running'));
  // Marks the nodes: a redraw would replace them.
  await page.evaluate(() => {
    document.querySelector('.event-card').dataset.marked = '';
    window.countWrites = 0;
    new MutationObserver((records) => { window.countWrites += records.length; })
      .observe(document.getElementById('resultCount'), { childList: true, characterData: true, subtree: true });
  });

  await setTime(page, '11:00'); // 12:00 or 13:00 in Berlin, the market runs from 10 to 16
  await expect(focused).toContainText(t('event.running'));
  await expect(focused).toBeFocused();
  await expect(page.locator('[data-marked]')).toHaveCount(1);
  expect(await page.evaluate(() => window.countWrites)).toBe(0);
});

test('a new day keeps the focus on an event that is still listed', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('button', { name: t('filter.label'), exact: true }).click();
  await page.getByRole('button', { name: t('period.week') }).click();
  await card(page, EVENTS.tomorrow).focus();

  await setTime(page, '23:30'); // after midnight in Berlin
  await expect(cardHeading(page, EVENTS.market)).toBeHidden();
  await expect(card(page, EVENTS.tomorrow)).toBeFocused();
});

test('a suggestion is picked when the pointer is released on it', async ({ page }) => {
  await page.goto('/');
  const search = page.getByRole('combobox', { name: t('backend.search.label') });
  await search.fill('flohm');
  const option = page.getByRole('option', { name: `${EVENTS.market} ${t('search.name')} ${t('list.eventCount', { count: 1 })}` });

  await option.hover();
  await page.mouse.down();
  await page.mouse.move(5, 400);
  await page.mouse.up();
  await expect(search).toHaveValue('flohm');
  await expect(option).toBeVisible();

  await option.click();
  await expect(search).toHaveValue(EVENTS.market);
  await expect(search).toBeFocused();
  await expect(option).toBeHidden();
});

test('without a clipboard the link stays in a field until it is closed', async ({ page }) => {
  await page.addInitScript(() => {
    Object.defineProperty(navigator, 'clipboard', { value: undefined });
    Object.defineProperty(navigator, 'share', { value: undefined });
  });
  await page.goto('/');
  await card(page, EVENTS.market).click();
  const share = page.getByRole('button', { name: t('event.share') });
  await share.press('Enter');

  const dialog = page.getByRole('dialog', { name: t('share.link') });
  const field = dialog.getByRole('textbox', { name: t('share.link') });
  await expect(field).toBeFocused();
  await expect(field).toHaveValue(page.url());

  await dialog.getByRole('button', { name: t('common.close') }).press('Enter');
  await expect(dialog).toBeHidden();
  await expect(share).toBeFocused();
});

test('copying in the subscribe dialog is announced inside the dialog', async ({ page }) => {
  await page.addInitScript(() => {
    Object.defineProperty(navigator, 'clipboard', { value: { writeText: async () => {} } });
  });
  await page.goto('/');
  await page.getByRole('button', { name: t('filter.label'), exact: true }).click();
  await page.getByRole('button', { name: t('backend.filter.subscribe') }).click();
  const dialog = page.getByRole('dialog', { name: t('subscribe.title') });
  await dialog.getByRole('button', { name: t('subscribe.copy') }).first().click();
  await expect(dialog.getByRole('status')).toHaveText(t('common.linkCopied'));
});
