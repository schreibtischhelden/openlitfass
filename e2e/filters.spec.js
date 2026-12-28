// The filters: a sheet below 64rem, a sidebar from there on, and the chosen
// ones as chips above the list. The example day has two events, one in Markt
// and one in Sport.
import { at, cardHeading, EVENTS, EVENTS_PATH, expect, t, test } from './fixtures.js';

const PHONE = { width: 375, height: 700 };
const toggle = (page) => page.getByRole('button', { name: t('filter.label'), exact: true });
const sheet = (page) => page.getByRole('dialog', { name: t('filter.label') });
const sidebar = (page) => page.getByRole('complementary', { name: t('filter.label') });
const chosen = (page) => page.getByRole('group', { name: t('filter.active') }).getByRole('button');
const chip = (scope, name) => scope.getByRole('group', { name: t('backend.filter.categories') }).getByRole('button', { name, exact: true });
const show = (page, count) => sheet(page).getByRole('button', { name: t('filter.show', { count }), exact: true });
const count = (page) => page.locator('#resultCount');

test.describe('on a phone', () => {
  test.use({ viewport: PHONE });

  test.beforeEach(async ({ page }) => {
    await page.goto(EVENTS_PATH);
    await expect(sidebar(page)).toBeHidden();
    await toggle(page).press('Enter');
    await expect(sheet(page)).toBeVisible();
  });

  test('the sheet lies over the list and leaves it in its place', async ({ page }) => {
    const top = () => page.locator('#eventGroups').evaluate((groups) => groups.getBoundingClientRect().top);
    const opened = await top();
    // It slides in: measure once it has arrived.
    await expect.poll(async () => {
      const { y, height } = await sheet(page).boundingBox();
      return Math.round(y + height);
    }).toBe(PHONE.height);
    const box = await sheet(page).boundingBox();
    expect(box.y).toBeGreaterThan(PHONE.height * 0.1);
    await sheet(page).getByRole('button', { name: t('common.close') }).click();
    await expect(sheet(page)).toBeHidden();
    expect(await top()).toBe(opened);
  });

  test('its button says how many events the list shows and leads to them', async ({ page }) => {
    await expect(show(page, 2)).toBeVisible();
    await expect(count(page)).toHaveText(t('list.eventCount', { count: 2 }));

    await chip(sheet(page), 'Markt').click();
    await expect(show(page, 1)).toBeVisible();
    await expect(sheet(page).getByRole('status')).toHaveText(t('list.eventCount', { count: 1 }));

    await show(page, 1).click();
    await expect(sheet(page)).toBeHidden();
    await expect(count(page)).toHaveText(t('list.eventCount', { count: 1 }));
    await expect(page.locator('.event-card')).toHaveCount(1);
    await expect(toggle(page)).toHaveText('1');
  });

  test('"Zurücksetzen" takes back every choice and goes on at the first one', async ({ page }) => {
    const reset = sheet(page).getByRole('button', { name: t('common.reset') });
    await expect(reset).toBeHidden();
    await chip(sheet(page), 'Markt').click();
    await sheet(page).getByRole('button', { name: t('attribute.free') }).click();
    await reset.press('Enter');

    await expect(reset).toBeHidden();
    await expect(show(page, 2)).toBeVisible();
    await expect(sheet(page).locator('.filter-panel button').first()).toBeFocused();
  });

  test('the focus stays in the sheet, and Escape returns it to the filter button', async ({ page }) => {
    // Further than the sheet has controls. The browser may take a turn itself.
    const controls = await sheet(page).getByRole('button').count();
    for (let i = 0; i < controls + 3; i++) {
      await page.keyboard.press('Tab');
      expect(await page.evaluate(() => {
        const { activeElement } = document;
        return activeElement === document.body || activeElement.closest('dialog') !== null;
      })).toBe(true);
    }
    // The arrow keys do not page the list behind the sheet.
    await page.keyboard.press('ArrowRight');
    expect(new URL(page.url()).hash).toBe('');
    await page.keyboard.press('Escape');
    await expect(sheet(page)).toBeHidden();
    await expect(toggle(page)).toBeFocused();
  });

  test('a tap beside the sheet closes it', async ({ page }) => {
    await page.mouse.click(PHONE.width / 2, 10);
    await expect(sheet(page)).toBeHidden();
  });

  test('a wider window turns the sheet into the sidebar and keeps the choice', async ({ page }) => {
    await chip(sheet(page), 'Markt').press('Enter');
    await page.setViewportSize({ width: 1024, height: 700 });
    await expect(sheet(page)).toBeHidden();
    await expect(chip(sidebar(page), 'Markt')).toHaveAttribute('aria-pressed', 'true');
    await expect(toggle(page)).toBeHidden();

    await page.setViewportSize(PHONE);
    await toggle(page).click();
    await expect(chip(sheet(page), 'Markt')).toBeVisible();
  });
});

// Both hold back what the app does after a resize, to force an order that the
// browser takes only now and then.
test.describe('when the window becomes narrow again', () => {
  test.use({ viewport: PHONE });
  const WIDE = { width: 1024, height: 700 };
  const release = (page) => page.evaluate(() => window.held.splice(0).forEach((run) => run()));

  test('the filter button is in its place before the app has measured again', async ({ page }) => {
    await page.addInitScript(() => {
      const later = window.setTimeout.bind(window);
      window.held = [];
      window.setTimeout = (run, ...rest) => (window.hold ? window.held.push(run) : later(run, ...rest));
    });
    await page.goto(EVENTS_PATH);
    const place = await toggle(page).boundingBox();
    await page.setViewportSize(WIDE);
    // The app has measured the header, which stays at the top here.
    const { height } = await page.getByRole('banner').boundingBox();
    await expect(page.locator('html')).toHaveAttribute('style', new RegExp(`: ${height}px`));

    await page.evaluate(() => { window.hold = true; });
    await page.setViewportSize(PHONE);
    expect(await toggle(page).boundingBox()).toEqual(place);
    await toggle(page).click();
    await expect(sheet(page)).toBeVisible();
  });

  test('a sheet opened before the media query reports the change stays open', async ({ page }) => {
    await page.addInitScript(() => {
      const listen = MediaQueryList.prototype.addEventListener;
      window.held = [];
      MediaQueryList.prototype.addEventListener = function (type, run, options) {
        listen.call(this, type, (event) => (window.hold ? window.held.push(() => run(event)) : run(event)), options);
      };
    });
    await page.goto(EVENTS_PATH);
    await page.setViewportSize(WIDE);
    await expect(chip(sidebar(page), 'Markt')).toBeVisible();

    await page.evaluate(() => { window.hold = true; });
    await page.setViewportSize(PHONE);
    await expect.poll(() => page.evaluate(() => window.held.length)).toBeGreaterThan(0);
    await toggle(page).click();
    await expect(chip(sheet(page), 'Markt')).toBeVisible();
    await release(page);
    await expect(chip(sheet(page), 'Markt')).toBeVisible();
  });
});

test('the sidebar is there from 64rem on, only next to the list', async ({ page }) => {
  await page.setViewportSize({ width: 1023, height: 700 });
  await page.goto(EVENTS_PATH);
  await expect(toggle(page)).toBeVisible();
  await expect(sidebar(page)).toBeHidden();
  await page.setViewportSize({ width: 1024, height: 700 });
  await expect(sidebar(page)).toBeVisible();
  await expect(toggle(page)).toBeHidden();
  const { x, width } = await sidebar(page).boundingBox();
  expect((await page.locator('#viewList').boundingBox()).x).toBeGreaterThanOrEqual(x + width);

  for (const [address, heading] of [[at('saved'), t('list.savedHeading')], [at('about'), 'Musterstadt-Termine']]) {
    await page.goto(address);
    await expect(page.getByRole('heading', { level: 1, name: heading })).toBeVisible();
    await expect(sidebar(page)).toBeHidden();
  }
});

test('a chosen filter is a chip above the list that removes it, but not among the saved events', async ({ page }) => {
  await page.goto(EVENTS_PATH);
  await chip(sidebar(page), 'Markt').click();
  await expect(chosen(page)).toHaveText(['Markt']);
  await expect(cardHeading(page, EVENTS.sport)).toBeHidden();

  const entry = (key) => page.getByRole('navigation', { name: t('backend.nav.label') }).getByRole('link', { name: t(key) });
  await entry('list.savedHeading').click();
  await expect(chosen(page)).toHaveCount(0);
  await entry('list.heading').click();
  await chosen(page).click();
  await expect(cardHeading(page, EVENTS.sport)).toBeVisible();
  await expect(chip(sidebar(page), 'Markt')).toHaveAttribute('aria-pressed', 'false');
});

test('the head of the sidebar counts the matches only while the list is narrowed', async ({ page }) => {
  await page.goto(EVENTS_PATH);
  await expect(cardHeading(page, EVENTS.market)).toBeVisible();
  const inHead = sidebar(page).locator('.filter-head__count');
  await expect(inHead).toBeHidden();

  await chip(sidebar(page), 'Markt').click();
  await expect(inHead).toHaveText(t('list.eventCount', { count: 1 }));
  await chosen(page).click();
  await expect(inHead).toBeHidden();

  await page.getByRole('combobox', { name: t('backend.search.label') }).fill('gibtesnicht');
  await expect(inHead).toHaveText(t('list.eventCount', { count: 0 }));
});

test('a chosen chip carries a check mark and keeps its width', async ({ page }) => {
  await page.goto(EVENTS_PATH);
  const market = chip(sidebar(page), 'Markt');
  const mark = () => market.evaluate((button) => getComputedStyle(button, '::before').content);
  const { width } = await market.boundingBox();
  expect(await mark()).toBe('none');
  await market.click();
  expect(await mark()).toBe('""');
  expect(Math.abs((await market.boundingBox()).width - width)).toBeLessThan(1);
});

test('sub-categories unfold on demand, below their name', async ({ page }) => {
  await page.goto(EVENTS_PATH);
  const unfold = chip(sidebar(page), t('filter.subcategories', { name: 'Kultur' }));
  const group = sidebar(page).getByRole('group', { name: t('filter.subcategories', { name: 'Kultur' }) });
  await expect(unfold).toHaveAttribute('aria-expanded', 'false');
  await expect(group).toBeHidden();
  await unfold.press('Enter');
  await expect(unfold).toHaveAttribute('aria-expanded', 'true');
  await expect(unfold).toBeFocused();

  // The category includes them, one of them narrows it down.
  await chip(sidebar(page), 'Kultur').click();
  await expect(group.getByRole('button', { name: 'Theater' })).toHaveAttribute('aria-pressed', 'true');
  await group.getByRole('button', { name: 'Theater' }).click();
  await expect(chosen(page)).toHaveText(['Theater']);
});

test('rare categories are behind "Mehr", a chosen one is in sight', async ({ page }) => {
  await page.goto(EVENTS_PATH);
  const more = chip(sidebar(page), t('filter.more'));
  await expect(chip(sidebar(page), 'Unkategorisiert')).toBeVisible();
  await expect(chip(sidebar(page), 'Beratung')).toBeHidden();
  await more.click();
  await chip(sidebar(page), 'Beratung').click();
  await more.click();
  await expect(chip(sidebar(page), 'Beratung')).toBeHidden();
  // Any further choice shows again what is chosen.
  await chip(sidebar(page), 'Markt').click();
  await expect(chip(sidebar(page), 'Beratung')).toBeVisible();
});
