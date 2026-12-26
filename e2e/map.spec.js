// The map: moving it, its edge, and tiles of the site's own. The instance of
// the suite has the tiles of OpenStreetMap; the tests with own tiles change
// what build-site wrote into the page.
import { at, card, EVENTS, EVENTS_PATH, expect, t, test } from './fixtures.js';

const OSM = 'https://tile.openstreetmap.org/**';
const AREA = { south: 51.13, west: 10.43, north: 51.19, east: 10.51 };
const OWN = { tiles: 'tiles/{z}/{x}/{y}.webp', area: AREA, minZoom: 13, maxZoom: 16 };

test.use({ serviceWorkers: 'block' });

const map = (page) => page.locator('.map-snippet__map:visible');
const zoomIn = (page) => page.getByRole('button', { name: t('map.zoomIn') });
const zoomOut = (page) => page.getByRole('button', { name: t('map.zoomOut') });
const image = { contentType: 'image/svg+xml', body: '<svg xmlns="http://www.w3.org/2000/svg" width="256" height="256"/>' };

// Answers the tiles and lists the paths "zoom/column/row" the page asked for.
async function serveTiles(page, url) {
  const paths = [];
  await page.route(url, (route) => {
    paths.push(/(\d+\/\d+\/\d+)\.\w+$/.exec(route.request().url())[1]);
    return route.fulfill(image);
  });
  return paths;
}

async function useOwnTiles(page, view = OWN) {
  await page.route((url) => url.pathname.endsWith('/') || url.pathname.endsWith('.html'), async (route) => {
    const response = await route.fetch();
    const text = await response.text();
    await route.fulfill({ response, body: text.replace(/(id="map">)[^<]*/, (_, tag) => tag + JSON.stringify(view)) });
  });
  return serveTiles(page, /\/tiles\/\d/);
}

const markOffset = async (page) => {
  const frame = await map(page).boundingBox();
  const mark = await page.locator('#viewDetail .map-snippet__marks > *').boundingBox();
  return { x: mark.x + mark.width / 2 - frame.x - frame.width / 2, y: mark.y + mark.height / 2 - frame.y - frame.height / 2 };
};

test('own tiles load without a click and without another server', async ({ page }) => {
  const others = await serveTiles(page, OSM);
  const own = await useOwnTiles(page);

  await page.goto(EVENTS_PATH);
  await card(page, EVENTS.market).click();

  await expect(map(page)).toBeVisible();
  await expect(page.getByRole('button', { name: t('map.load') })).toHaveCount(0);
  await expect.poll(() => own.length).toBeGreaterThan(0);
  expect(own.every((path) => path.startsWith('16/'))).toBe(true);
  expect(others).toEqual([]);
});

test('own tiles wait for a click when the visitor has chosen that', async ({ page }) => {
  const own = await useOwnTiles(page);
  await page.addInitScript(() => localStorage.setItem('openlitfass:settings', '{"v":"0.6.0","rev":0,"maps":"click"}'));

  await page.goto(EVENTS_PATH);
  await card(page, EVENTS.market).click();
  await expect(page.getByRole('button', { name: t('map.load') })).toBeVisible();
  expect(own).toEqual([]);
});

test('beyond the area of own tiles there is the route only', async ({ page }) => {
  const own = await useOwnTiles(page, { ...OWN, area: { ...AREA, south: 51.18 } });

  await page.goto(EVENTS_PATH);
  await card(page, EVENTS.market).click();

  await expect(page.locator('#viewDetail').getByRole('link', { name: t('map.route') })).toBeVisible();
  await expect(map(page)).toHaveCount(0);
  expect(own).toEqual([]);
});

test('a static page has the same map', async ({ page }) => {
  const own = await useOwnTiles(page, { ...OWN, tiles: '../tiles/{z}/{x}/{y}.webp' });
  await page.goto(EVENTS_PATH);
  const id = await page.evaluate(async (title) => {
    const { events } = await (await fetch('/data/events.json')).json();
    return events.find((event) => event.title === title).id;
  }, EVENTS.market);

  await page.goto(`${EVENTS_PATH}${id}.html`);

  await expect(map(page)).toBeVisible();
  await expect.poll(() => own.length).toBeGreaterThan(0);
});

test.describe('moving the map', () => {
  let paths;

  test.beforeEach(async ({ page }) => {
    paths = await useOwnTiles(page);
    await page.goto(EVENTS_PATH);
    await card(page, EVENTS.market).click();
    await expect.poll(() => paths.length).toBeGreaterThan(0);
  });

  test('dragging moves the point along', async ({ page }) => {
    const before = await markOffset(page);
    const box = await map(page).boundingBox();
    const [x, y] = [box.x + box.width / 2, box.y + box.height / 2];
    await page.mouse.move(x, y);
    await page.mouse.down();
    await page.mouse.move(x + 30, y + 20);
    await page.mouse.move(x + 60, y + 40);
    await page.mouse.up();

    const after = await markOffset(page);
    expect(Math.abs(after.x - before.x - 60)).toBeLessThanOrEqual(1);
    expect(Math.abs(after.y - before.y - 40)).toBeLessThanOrEqual(1);
  });

  test('the arrow keys move it, plus and minus zoom, the page stays', async ({ page }) => {
    const before = await markOffset(page);
    await map(page).focus();
    await page.keyboard.press('ArrowRight');
    await expect.poll(async () => Math.round((await markOffset(page)).x - before.x)).toBe(-80);
    await expect(page.getByRole('heading', { level: 1, name: EVENTS.market })).toBeVisible();

    await page.keyboard.press('-');
    await expect.poll(() => paths.some((path) => path.startsWith('15/'))).toBe(true);
    await page.keyboard.press('+');
    await expect(zoomIn(page)).toHaveAttribute('aria-disabled', 'true');
  });

  test('the buttons zoom between the lowest and the highest level', async ({ page }) => {
    await expect(zoomIn(page)).toHaveAttribute('aria-disabled', 'true');
    for (let i = 0; i < 3; i++) await zoomOut(page).click();
    await expect(zoomOut(page)).toHaveAttribute('aria-disabled', 'true');
    await zoomOut(page).click({ force: true }); // Playwright waits for an enabled button otherwise
    await expect(zoomOut(page)).toBeFocused();
    const zooms = new Set(paths.map((path) => Number(path.split('/')[0])));
    expect([...zooms].sort()).toEqual([13, 14, 15, 16]);
  });

  test('it ends at the edge of the area', async ({ page }) => {
    await map(page).focus();
    for (const key of ['ArrowLeft', 'ArrowUp']) {
      for (let i = 0; i < 60; i++) await page.keyboard.press(key);
    }
    // The corner of the area is the corner of the map.
    const n = 2 ** 16;
    const column = Math.floor((AREA.west + 180) / 360 * n);
    const rad = AREA.north * Math.PI / 180;
    const row = Math.floor((1 - Math.log(Math.tan(rad) + 1 / Math.cos(rad)) / Math.PI) / 2 * n);
    await expect.poll(() => paths.includes(`16/${column}/${row}`)).toBe(true);
    expect(paths.every((path) => Number(path.split('/')[1]) >= column && Number(path.split('/')[2]) >= row)).toBe(true);
  });

  test('the wheel zooms only with Ctrl', async ({ page, browserName }) => {
    test.skip(browserName === 'webkit', 'WebKit does not report Ctrl with the wheel of the test mouse');
    const box = await map(page).boundingBox();
    await page.mouse.move(box.x + 50, box.y + 50);
    await page.mouse.wheel(0, 100);
    await expect(zoomIn(page)).toHaveAttribute('aria-disabled', 'true');
    await page.keyboard.down('Control');
    await page.mouse.wheel(0, 100);
    await page.keyboard.up('Control');
    await expect(zoomIn(page)).toHaveAttribute('aria-disabled', 'false');
  });
});

test('a point of the overview map leads to its place, a drag across it does not', async ({ page }) => {
  await useOwnTiles(page);
  await page.goto(at('places'));
  const point = map(page).locator('.places-map__point').first();
  const name = await point.getAttribute('title');
  await expect(point).toBeVisible();

  const { x, y } = await point.boundingBox();
  await page.mouse.move(x + 6, y + 6);
  await page.mouse.down();
  await page.mouse.move(x + 26, y + 6);
  await page.mouse.move(x + 36, y + 6);
  await page.mouse.up();
  await expect(page).toHaveURL(at('places'));

  await point.click();
  await expect(page.getByRole('heading', { level: 1, name })).toBeVisible();
});
