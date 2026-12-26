// Automated accessibility pass: axe runs the WCAG 2.0, 2.1 and 2.2 level A
// and AA rules against every view, in both colour schemes. See "Accessibility
// checks" in README.md for what to do with a finding.
//
// Chromium only (playwright.config.js): axe judges the DOM and the computed
// styles, which hardly differ between the engines. One interface language
// only: the markup is the same in both, except for the lang attributes of
// content in another language, which the pages below /en/ cover.
import AxeBuilder from '@axe-core/playwright';
import { at, card, cardHeading, EMBED_PATH, EVENTS, EVENTS_PATH, expect, language, pathOf, t, test } from './fixtures.js';

test.skip(language !== 'de', 'the markup does not depend on the interface language');
// Without it the service worker answers, and the pages under test are older copies.
test.use({ serviceWorkers: 'block' });

const TAGS = ['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa'];

// Findings that are not fixed yet. Narrow: one rule on one selector, with the
// issue that tracks it, e.g.
//   { rule: 'color-contrast', selector: '.badge', issue: 999 }
// Never switch a rule off as a whole.
const KNOWN = [];

const day = process.env.E2E_DATE;
const PHONE = { width: 375, height: 700 };
const WIDE = { width: 1280, height: 800 };

const known = (rule, target) => KNOWN.some((entry) => entry.rule === rule && target.includes(entry.selector));

// Every finding as one line, so that a failure names rule, place and reason.
async function findings(page, scheme) {
  const { violations } = await new AxeBuilder({ page }).withTags(TAGS).analyze();
  return violations.flatMap(({ id, nodes }) => nodes
    .map((node) => ({ target: node.target.join(' '), why: node.failureSummary.replace(/\s+/g, ' ') }))
    .filter(({ target }) => !known(id, target))
    .map(({ target, why }) => `${scheme}: ${id}: ${target}: ${why}`));
}

async function expectAccessible(page) {
  const all = [];
  for (const colorScheme of ['light', 'dark']) {
    // No transitions, so that the colours are the final ones at once.
    await page.emulateMedia({ colorScheme, reducedMotion: 'reduce' });
    all.push(...await findings(page, colorScheme));
  }
  expect(all).toEqual([]);
}

async function start(page, address = EVENTS_PATH, viewport = WIDE) {
  await page.setViewportSize(viewport);
  await page.goto(address);
}

const visible = (page, title = EVENTS.market) => expect(cardHeading(page, title)).toBeVisible();
const heading = (page, name) => expect(page.getByRole('heading', { level: 1, name })).toBeVisible();
const search = (page) => page.locator('#searchInput');

test('list of a day with the sidebar', async ({ page }) => {
  await start(page);
  await visible(page);
  await page.getByRole('button', { name: t('filter.subcategories', { name: 'Kultur' }), exact: true }).click();
  await expectAccessible(page);
});

test('list on a phone, and the filters as a sheet', async ({ page }) => {
  await start(page, EVENTS_PATH, PHONE);
  await visible(page);
  await expectAccessible(page);
  await page.getByRole('button', { name: t('filter.label'), exact: true }).click();
  await expect(page.getByRole('dialog', { name: t('filter.label') })).toBeInViewport({ ratio: 1 });
  await expectAccessible(page);
});

test('week in columns', async ({ page }) => {
  await start(page, at('period', day));
  await visible(page);
  await expectAccessible(page);
});

test('search with suggestions, commands and without matches', async ({ page }) => {
  await start(page);
  await visible(page);
  const options = page.getByRole('listbox', { name: t('backend.search.suggestions') }).getByRole('option');
  await search(page).fill('markt');
  await search(page).press('ArrowDown');
  await expect(options.first()).toHaveAttribute('aria-selected', 'true');
  await expectAccessible(page);

  await search(page).fill('/');
  await expect(options.first()).toBeVisible();
  await expectAccessible(page);

  await search(page).fill('gibtesnicht');
  await expect(page.locator('.empty-state:visible')).toBeVisible();
  await expectAccessible(page);
});

test('detail of an event, and it among the saved ones', async ({ page }) => {
  await start(page);
  await visible(page);
  await card(page, EVENTS.market).click();
  await heading(page, EVENTS.market);
  await expectAccessible(page);

  await page.getByRole('button', { name: t('event.save') }).click();
  await start(page, at('saved'));
  await visible(page);
  await expectAccessible(page);
});

test('places and one place', async ({ page }) => {
  await start(page, at('places'));
  await expect(page.locator('.place-card')).toHaveCount(3);
  await expectAccessible(page);

  await start(page, at('places', 'marktplatz'));
  await heading(page, 'Marktplatz');
  await expectAccessible(page);
});

test('about with the settings', async ({ page }) => {
  await start(page, at('about'));
  await expect(page.locator('#viewAbout')).toBeVisible();
  await expectAccessible(page);
});

test('the embed', async ({ page }) => {
  await start(page, EMBED_PATH);
  await visible(page);
  await expectAccessible(page);
});

test('static pages: an event, a month, the error page', async ({ page }) => {
  await start(page, EVENTS_PATH);
  await page.getByRole('link', { name: EVENTS.market }).click();
  await heading(page, EVENTS.market);
  await expectAccessible(page);

  await start(page, `${EVENTS_PATH}${day.slice(0, 7)}/`);
  await expect(page.locator('.day-heading').first()).toBeVisible();
  await expectAccessible(page);

  await start(page, `${EVENTS_PATH}laengst-vorbei.html`);
  await heading(page, t('missing.page'));
  await expectAccessible(page);
});

test('content in another language than the page', async ({ page }) => {
  await start(page, pathOf('events', 'en'));
  await visible(page);
  await expectAccessible(page);

  await start(page, `${pathOf('events', 'en')}${process.env.E2E_DATE.slice(0, 7)}/`);
  await page.getByRole('link', { name: EVENTS.market }).click();
  await heading(page, EVENTS.market);
  await expectAccessible(page);
});
