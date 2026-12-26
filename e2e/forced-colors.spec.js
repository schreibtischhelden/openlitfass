// Forced colours, e.g. the contrast themes of Windows: the system replaces the
// colours, so states have to show in borders and system colours.
import { at, card, EVENTS, EVENTS_PATH, expect, language, t, test } from './fixtures.js';

// The service worker would answer before the route below.
test.use({ serviceWorkers: 'block' });
test.skip(({ browserName }) => browserName === 'webkit', 'WebKit has no forced colours');

// One event in every state, seen at 13:00 or 14:00 in Berlin.
const STATES = [
  { id: 'ended', title: 'Frühstück', startTime: '08:00', endTime: '10:00' },
  { id: 'running', title: 'Flohmarkt', startTime: '11:00', endTime: '17:00' },
  { id: 'cancelled', title: 'Führung', startTime: '18:00', cancelled: true },
  { id: 'sold-out', title: 'Konzert', startTime: '19:00', soldOut: true },
  { id: 'saved', title: 'Lesung', startTime: '20:00' },
];

test.beforeEach(async ({ page }) => {
  await page.clock.setFixedTime(new Date(`${process.env.E2E_DATE}T12:00:00Z`));
  await page.emulateMedia({ forcedColors: 'active', colorScheme: 'light' });
  await page.route('**/data/events.json', async (route) => {
    const response = await route.fetch();
    const data = await response.json();
    const { endTime, ...model } = data.events.find((event) => event.title === EVENTS.market);
    data.events = STATES.map((state) => ({ ...model, ...state }));
    await route.fulfill({ response, json: data });
  });
});

// A system colour as the browser reports it.
const system = (page, name) => page.evaluate((color) => {
  const probe = document.body.appendChild(document.createElement('i'));
  probe.style.color = color;
  const { color: value } = getComputedStyle(probe);
  probe.remove();
  return value;
}, name);

const star = (page, title) => page.getByRole('button', { name: `${t('event.save')}: ${title}` });
const savedStar = (page, title) => page.getByRole('button', { name: `${t('event.unsave')}: ${title}` });

test('what is selected or has the focus shows in the selection colour', async ({ page }) => {
  await page.goto(EVENTS_PATH);
  const highlight = await system(page, 'Highlight');
  expect(highlight).not.toBe(await system(page, 'CanvasText'));

  await star(page, 'Lesung').click();
  await expect(savedStar(page, 'Lesung')).toHaveCSS('color', highlight);
  await expect(star(page, 'Konzert')).not.toHaveCSS('color', highlight);

  const navigation = page.getByRole('navigation', { name: t('backend.nav.label') });
  await expect(navigation.locator('[aria-current="page"]')).toHaveCSS('border-bottom-color', highlight);
  await expect(navigation.locator('a:not([aria-current])').first()).toHaveCSS('border-bottom-color', await system(page, 'Canvas'));

  await page.keyboard.press('Tab');
  await expect(page.locator(':focus-visible')).toHaveCSS('outline-color', highlight);

  // A chosen filter in the sidebar.
  const category = page.getByRole('group', { name: t('backend.filter.categories') }).getByRole('button', { name: 'Markt', exact: true });
  await category.click();
  await expect(category).toHaveCSS('border-top-color', highlight);

  // A command suggestion.
  const search = page.getByRole('combobox', { name: t('backend.search.label') });
  await search.fill('/');
  await search.press('ArrowDown');
  await expect(page.getByRole('option', { selected: true })).toHaveCSS('outline-color', highlight);

  await page.goto(at('settings'));
  const chosen = page.getByRole('group', { name: t('settings.theme') }).locator('.chip.is-active');
  await expect(chosen).toHaveCSS('border-top-color', highlight);
  await expect(chosen).toHaveCSS('border-top-width', '2px');
});

test('every state of a card has a text with a border', async ({ page }) => {
  await page.goto(EVENTS_PATH);
  for (const [title, text] of [['Frühstück', 'event.ended'], ['Flohmarkt', 'event.running'], ['Führung', 'event.cancelled'], ['Konzert', 'event.soldOut']]) {
    const badge = card(page, title).getByText(t(text), { exact: true });
    await expect(badge).toBeVisible();
    await expect(badge).toHaveCSS('border-top-style', 'solid');
    await expect(badge).toHaveCSS('border-top-width', '1px');
  }
});

// The picture changes on purpose: E2E_ARGS="--project=chromium
// forced-colors.spec.js --update-snapshots" scripts/check.sh e2e
test('the list looks as before', async ({ page, browserName }) => {
  test.skip(browserName !== 'chromium', 'one browser is enough for the picture');
  await page.setViewportSize({ width: 375, height: 900 });
  await page.goto(EVENTS_PATH);
  await star(page, 'Lesung').click();
  await page.mouse.move(0, 0);
  await expect(page.locator('.event-list')).toHaveScreenshot(`forced-colors-list-${language}.png`, { maxDiffPixelRatio: 0.01 });
});
