// The frame of the app at the widths where it changes: header, navigation,
// date bar and what stays in sight while scrolling.
import { at, EVENTS_PATH, expect, t, test } from './fixtures.js';

// The service worker would answer before the route below.
test.use({ serviceWorkers: 'block' });

// A day long enough to scroll: an event every half hour from 8:00 on, each
// 40 minutes long, and one event on the day after.
// change may alter the events before the page gets them.
const serveLongDay = (page, change = () => {}) => page.route('**/data/events.json', async (route) => {
  const response = await route.fetch();
  const data = await response.json();
  const time = (minutes) => `${String(Math.floor(minutes / 60)).padStart(2, '0')}:${String(minutes % 60).padStart(2, '0')}`;
  const model = data.events.find((event) => event.date === process.env.E2E_DATE);
  data.events = Array.from({ length: 28 }, (_, i) => ({
    ...model, id: `event-${i}`, title: `Termin ${i}`, startTime: time(480 + 30 * i), endTime: time(520 + 30 * i),
  }));
  const tomorrow = new Date(Date.parse(process.env.E2E_DATE) + 24 * 60 * 60 * 1000).toISOString().slice(0, 10);
  data.events.push({ ...model, id: 'later', title: 'Spaziergang', date: tomorrow });
  change(data.events);
  await route.fulfill({ response, json: data });
});

test.beforeEach(async ({ page }) => {
  await serveLongDay(page);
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

async function open(page, width, height, address = EVENTS_PATH) {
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

for (const address of [EVENTS_PATH, at('places'), at('saved'), at('about')]) {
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

test('on a phone the header scrolls away, the date bar stays', async ({ page }) => {
  await open(page, 375, 700);
  await page.evaluate(() => window.scrollTo(0, 1200));
  await expect(page.locator('.app-header__inner')).not.toBeInViewport();
  const top = (selector) => page.locator(selector).first().evaluate((element) => Math.round(element.getBoundingClientRect().top));
  await expect.poll(() => top('.toolbar')).toBe(0);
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
    for (const selector of ['.app-header', '.app-nav', '.toolbar']) {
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
    const covered = document.querySelector('.toolbar').getBoundingClientRect().bottom;
    return all.findIndex((card) => card.getBoundingClientRect().top >= covered);
  });
  await expect(cards.nth(next)).not.toHaveClass(/running|ended/);
  await expect(cards.nth(next - 1)).toContainText(t('event.running'));
  await expect(navigation(page)).toBeInViewport();
});

const strip = (page) => page.getByRole('list', { name: t('list.longRunning') });

// The first card below what stays at the top: what starts next.
const firstBelow = (page) => page.locator('.event-card').evaluateAll((all) => {
  const covered = document.querySelector('#longStrip').getBoundingClientRect().bottom;
  return Number(all.find((card) => card.getBoundingClientRect().top >= covered).dataset.start);
});

for (const [name, long] of [['one', 1], ['six', 6]]) {
  test(`with ${name} still running the list opens below the strip under the date bar`, async ({ page }) => {
    await serveLongDay(page, (events) => { events.slice(0, long).forEach((event, i) => { event.endTime = `${20 - i}:00`; }); });
    await page.clock.setFixedTime(new Date(`${process.env.E2E_DATE}T12:10:00Z`)); // 13:10 or 14:10 in Berlin
    await open(page, 375, 700);
    await expect(strip(page)).toBeInViewport();
    await expect(strip(page).getByRole('link')).toHaveCount(long);
    const next = await firstBelow(page);
    expect(next).toBeGreaterThanOrEqual(13 * 60 + 10);
    expect(next).toBeLessThan(15 * 60);
    // Not an entry of the list, so no event stands twice in it.
    await expect(page.locator('#eventGroups').getByRole('list', { name: t('list.longRunning') })).toHaveCount(0);
    await expect(page.locator('.event-card')).toHaveCount(28);
  });
}

test('the strip stays with the date bar, also when that is one line', async ({ page }) => {
  await serveLongDay(page, (events) => { events[0].endTime = '20:00'; });
  await page.clock.setFixedTime(new Date(`${process.env.E2E_DATE}T12:10:00Z`));
  await open(page, 375, 700);
  await page.evaluate(() => window.scrollBy(0, 600));
  await expect(page.locator('.date-line')).toBeVisible();
  await expect(strip(page)).toBeInViewport({ ratio: 1 });

  await strip(page).getByRole('link').click();
  await expect(page.getByRole('heading', { level: 1, name: 'Termin 0' })).toBeVisible();
  await page.goBack();
  await expect(strip(page).getByRole('link')).toBeFocused();
});

test('the strip holds an event only while its card is off screen, the list stays in place', async ({ page }) => {
  await serveLongDay(page, (events) => { events[0].endTime = '20:00'; events[10].endTime = '19:00'; });
  await page.clock.setFixedTime(new Date(`${process.env.E2E_DATE}T12:10:00Z`));
  await open(page, 375, 700);
  const entries = strip(page).getByRole('link');
  await expect(entries).toHaveCount(2);
  const card = page.locator('.event-card').nth(10);
  const place = () => card.evaluate((element) => Math.round(element.getBoundingClientRect().top));

  // Brings the card of the second below the bar: it leaves the strip, the first stays.
  await card.evaluate((element) => {
    const covered = document.querySelector('#longStrip').getBoundingClientRect().bottom;
    window.scrollBy(0, element.getBoundingClientRect().top - covered - 8);
  });
  await expect(entries).toHaveCount(1);
  await expect(entries).toContainText('Termin 0');
  const before = await place();
  await page.waitForTimeout(300);
  expect(Math.abs(await place() - before)).toBeLessThanOrEqual(1);

  await expect.poll(() => page.evaluate(() => document.querySelector('#longStrip').getAnimations({ subtree: true }).length)).toBe(0);
  expect(Math.abs(await place() - before)).toBeLessThanOrEqual(1);

  // At the top the first card is in sight, the other one far below.
  await page.evaluate(() => window.scrollTo(0, 0));
  await expect(entries).toHaveText([/Termin 10/]);
  // The strip covers no card there.
  await expect.poll(() => page.evaluate(() => Math.round(document.querySelector('.event-card').getBoundingClientRect().top
    - document.querySelector('#longStrip').getBoundingClientRect().bottom))).toBeGreaterThanOrEqual(0);
  // With every running card in sight there is no strip.
  await page.setViewportSize({ width: 375, height: 2400 });
  await expect(strip(page)).toHaveCount(0);

  await page.evaluate(() => window.scrollTo(0, 2000));
  await page.setViewportSize({ width: 375, height: 700 });
  await page.evaluate(() => window.scrollTo(0, 2500));
  await expect(entries).toHaveCount(2);
});

test('nothing in the page moves while the strip grows and shrinks', async ({ page }) => {
  await serveLongDay(page, (events) => { events[0].endTime = '20:00'; events[10].endTime = '19:00'; });
  await page.clock.setFixedTime(new Date(`${process.env.E2E_DATE}T12:10:00Z`));
  await open(page, 375, 700);
  await expect(strip(page)).toBeVisible();
  const card = page.locator('.event-card').nth(12);
  const before = await placeInPage(card);
  const settled = () => page.evaluate(() => Promise.all(document.querySelector('#longStrip')
    .getAnimations({ subtree: true }).map((animation) => animation.finished)));
  const seen = new Set();
  for (const step of [...Array(16).fill(-80), ...Array(16).fill(80)]) {
    const wanted = await page.evaluate((y) => Math.max(0, Math.round(window.scrollY) + y), step);
    await page.evaluate((y) => window.scrollBy(0, y), step);
    await page.waitForTimeout(300);
    await settled();
    expect(Math.abs(await placeInPage(card) - before)).toBeLessThanOrEqual(1);
    // The browser does not scroll on its own either.
    expect(Math.abs(await page.evaluate(() => window.scrollY) - wanted)).toBeLessThanOrEqual(1);
    seen.add(await strip(page).getByRole('link').count());
  }
  // Entries did leave and come back.
  expect(seen.size).toBeGreaterThan(1);
});

for (const [width, height] of [[375, 700], [1024, 700], [1400, 800]]) {
  test(`the strip is as wide as the cards and above them at ${width}px`, async ({ page }) => {
    await serveLongDay(page, (events) => { events[0].endTime = '20:00'; });
    await page.clock.setFixedTime(new Date(`${process.env.E2E_DATE}T12:10:00Z`));
    await open(page, width, height);
    await expect(strip(page)).toBeVisible();
    const edges = (selector) => page.locator(selector).first().evaluate((element) => {
      const { left, right } = element.getBoundingClientRect();
      return [left, right];
    });
    await expect.poll(async () => {
      const [bar, card] = [await edges('#longStrip'), await edges('.event-card')];
      return Math.max(Math.abs(bar[0] - card[0]), Math.abs(bar[1] - card[1]));
    }).toBeLessThanOrEqual(1);
  });
}

test('after paging to another day and back the strip is above the cards again', async ({ page }) => {
  await serveLongDay(page, (events) => { events[0].endTime = '20:00'; });
  await page.clock.setFixedTime(new Date(`${process.env.E2E_DATE}T12:10:00Z`));
  await open(page, 375, 700);
  await expect(strip(page)).toBeVisible();
  const cards = page.locator('.event-card');
  const view = page.locator('#viewList');
  // The list is changed while the view is still moved aside by the slide.
  for (const [key, count] of [['ArrowRight', 1], ['ArrowLeft', 28]]) {
    await page.keyboard.press(key);
    await expect(cards).toHaveCount(count);
    await expect(view).not.toHaveClass(/is-sliding/);
  }
  await expect(strip(page)).toBeVisible();
  await expect.poll(() => page.evaluate(() => {
    const left = (selector) => document.querySelector(selector).getBoundingClientRect().left;
    return Math.round(left('#longStrip') - left('.event-card'));
  })).toBe(0);
});

test('an entry returns when about a third of its card is left, not only when none is', async ({ page }) => {
  await serveLongDay(page, (events) => { events[0].endTime = '20:00'; events[10].endTime = '19:00'; });
  await page.clock.setFixedTime(new Date(`${process.env.E2E_DATE}T12:10:00Z`));
  await open(page, 375, 700);
  const entry = strip(page).getByRole('link', { name: /Termin 10/ });
  // Scrolls until this share of the card shows below the strip.
  const showShare = async (share) => {
    await page.locator('.event-card').nth(10).evaluate((card, wanted) => {
      const covered = document.querySelector('#longStrip').getBoundingClientRect().bottom;
      const { bottom, height } = card.getBoundingClientRect();
      window.scrollBy(0, Math.floor(bottom - covered - wanted * height));
    }, share);
    await page.waitForTimeout(500);
  };
  await showShare(1.4);
  await expect(entry).toHaveCount(0);
  // Pixel by pixel, as a slow finger does: the observer then reports the card
  // just below each of its thresholds.
  await showShare(0.42);
  await expect(entry).toHaveCount(0);
  const share = () => page.locator('.event-card').nth(10).evaluate(async (card) => {
    window.scrollBy(0, 1);
    await new Promise((resolve) => requestAnimationFrame(() => setTimeout(resolve, 50)));
    const { bottom, height } = card.getBoundingClientRect();
    return (bottom - document.querySelector('#longStrip').getBoundingClientRect().bottom) / height;
  });
  while (await share() > 0.29);
  await expect(entry).toHaveCount(1);
});

for (const [name, isLastHidden] of [['shown', false], ['hidden', true]]) {
  test(`below the strip is the gap between two entries, with the last running event ${name}`, async ({ page }) => {
    // The cards 0 and 1 are above the screen; card 10, which also runs, is
    // scrolled to, so its entry, the last one of the strip, is hidden.
    await serveLongDay(page, (events) => {
      // Each ends later than what starts next, which puts it into the strip.
      events[0].endTime = '21:00';
      events[1].endTime = '20:00';
      if (isLastHidden) events[10].endTime = '19:00';
    });
    await page.clock.setFixedTime(new Date(`${process.env.E2E_DATE}T12:10:00Z`));
    await open(page, 375, 700);
    await expect(strip(page)).toBeVisible();
    if (isLastHidden) {
      await page.locator('.event-card').nth(10).evaluate((card) => {
        window.scrollBy(0, card.getBoundingClientRect().top - document.querySelector('#longStrip').getBoundingClientRect().bottom - 50);
      });
    }
    await expect(strip(page).getByRole('link')).toHaveCount(2);
    await expect(page.locator('#longStrip li')).toHaveCount(isLastHidden ? 3 : 2);
    // Only the last entry in sight and the one before it count.
    const difference = () => page.locator('#longStrip').evaluate((bar) => {
      const boxes = [...bar.querySelectorAll('li:not([hidden]) .long-strip__item')].map((item) => item.getBoundingClientRect());
      if (boxes.length < 2) return Infinity;
      const [before, last] = boxes.slice(-2);
      return Math.abs((bar.getBoundingClientRect().bottom - last.bottom) - (last.top - before.bottom));
    });
    await expect.poll(difference).toBeLessThanOrEqual(0.5);
  });
}

test('a list without running events that outlast the next one has no strip', async ({ page }) => {
  await page.clock.setFixedTime(new Date(`${process.env.E2E_DATE}T12:10:00Z`));
  await open(page, 375, 700);
  await expect(strip(page)).toHaveCount(0);
});

test('a focused card is not hidden below the date bar', async ({ page }) => {
  await open(page, 375, 700);
  await page.locator('.event-card').nth(20).focus();
  await page.locator('.event-card').nth(8).focus();
  const covered = await page.locator('.toolbar').evaluate((bar) => bar.getBoundingClientRect().bottom);
  expect(await page.locator('.event-card').nth(8).evaluate((card) => card.getBoundingClientRect().top)).toBeGreaterThanOrEqual(covered - 1);
});

const toolbar = (page) => page.locator('.toolbar');
const height = (locator) => locator.evaluate((element) => element.offsetHeight);
const placeInPage = (locator) => locator.evaluate((element) => Math.round(element.getBoundingClientRect().top + window.scrollY));

test('on a phone the date bar is one line while scrolling down, and full again at the top', async ({ page }) => {
  await open(page, 375, 700);
  const line = page.locator('.date-line');
  const full = await height(toolbar(page));
  const card = page.locator('.event-card').nth(12);
  const before = await placeInPage(card);
  await expect(line).toBeHidden();

  await page.evaluate(() => window.scrollTo(0, 600));
  await expect(line).toBeVisible();
  expect(await height(toolbar(page))).toBeLessThan(full / 2);
  // Nothing in the page moves.
  expect(await placeInPage(card)).toBe(before);

  await page.evaluate(() => window.scrollBy(0, -200));
  await expect(line).toBeVisible();
  await line.click();
  await expect(line).toBeHidden();
  expect(await height(toolbar(page))).toBe(full);

  await page.evaluate(() => window.scrollBy(0, 200));
  await expect(line).toBeVisible();
  await page.evaluate(() => window.scrollTo(0, 0));
  await expect(line).toBeHidden();
});

test('the keyboard gets the whole date bar back when it reaches a hidden field', async ({ page }) => {
  await open(page, 375, 700);
  const line = page.locator('.date-line');
  await page.evaluate(() => window.scrollTo(0, 600));
  await expect(line).toBeVisible();
  await line.focus();
  await page.keyboard.press('Enter');
  await expect(page.locator('#periodFrom')).toBeFocused();
  await expect(line).toBeHidden();

  await page.locator('#periodFrom').blur();
  await page.evaluate(() => window.scrollBy(0, 200));
  await expect(line).toBeVisible();
  await page.getByRole('radio', { name: t('period.day') }).focus();
  await expect(line).toBeHidden();
});

test('a wide window keeps the date bar as it is', async ({ page }) => {
  await open(page, 1024, 800);
  const full = await height(toolbar(page));
  await page.evaluate(() => window.scrollTo(0, 600));
  await expect(page.locator('.date-line')).toBeHidden();
  expect(await height(toolbar(page))).toBe(full);
});

test('About and Settings stand below the list only without the bottom navigation', async ({ page }) => {
  await open(page, 375, 700);
  const footer = page.locator('#siteFooter');
  await expect(footer.getByRole('link', { name: t('about.label') })).toHaveCount(0);
  await expect(footer.getByRole('link', { name: t('settings.label') })).toHaveCount(0);
  await page.setViewportSize({ width: 1024, height: 800 });
  await expect(footer.getByRole('link', { name: t('about.label') })).toBeVisible();
  await expect(footer.getByRole('link', { name: t('settings.label') })).toBeVisible();
});

test('one day has no heading in sight: the date bar says which day it is', async ({ page }) => {
  await open(page, 375, 700);
  await expect(page.getByRole('heading', { level: 2, name: new RegExp(`^${t('date.today')} · `) })).toHaveClass(/sr-only/);
  await expect(page.locator('.date-box')).toContainText(t('date.today'));
  await page.evaluate(() => window.scrollTo(0, 600));
  await expect(page.locator('.date-line')).toContainText(t('date.today'));
  await page.goto(at('weekend'));
  await expect(page.locator('#eventGroups .day-heading.sr-only')).toHaveCount(0);
});

test('stepping to another day keeps the date bar one line', async ({ page }) => {
  await open(page, 375, 700);
  await page.evaluate(() => window.scrollTo(0, 600));
  const line = page.locator('.date-line');
  await expect(line).toBeVisible();
  await page.getByRole('button', { name: t('period.later') }).click();
  await expect(line).toContainText(t('date.tomorrow'));
  await expect(page.locator('.event-card')).toHaveCount(1);
  await expect(line).toBeVisible();
  // No gap between the bar and the list.
  await expect.poll(() => page.evaluate(() => document.querySelector('.event-card').getBoundingClientRect().top
    - document.querySelector('.toolbar').getBoundingClientRect().bottom)).toBeLessThan(80);
  await page.getByRole('button', { name: t('period.earlier') }).click();
  await expect(line).toContainText(t('date.today'));
});
