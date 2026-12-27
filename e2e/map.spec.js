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

// Both in one step: the page may still be scrolling.
const markOffset = (page) => map(page).evaluate((element) => {
  const frame = element.getBoundingClientRect();
  const mark = element.querySelector('.map-snippet__marks > *').getBoundingClientRect();
  return { x: Math.round(mark.x + mark.width / 2 - frame.x - frame.width / 2), y: Math.round(mark.y + mark.height / 2 - frame.y - frame.height / 2) };
});

// The line around the area, from the top left corner inside the map.
const edgeOf = (page) => map(page).evaluate((element) => {
  const frame = element.getBoundingClientRect();
  const edge = element.querySelector('.map-snippet__edge');
  const { left, top, right, bottom } = edge.getBoundingClientRect();
  const x = frame.left + element.clientLeft;
  const y = frame.top + element.clientTop;
  return {
    line: { left: left - x, top: top - y, right: right - x, bottom: bottom - y },
    size: { width: element.clientWidth, height: element.clientHeight },
    colour: getComputedStyle(edge).borderTopColor,
    clip: element.querySelector('.map-snippet__tiles').style.clipPath
  };
});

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
  const load = page.getByRole('button', { name: t('map.load') });
  await expect(load).toBeVisible();
  await expect(page.locator('.map-snippet__note')).toHaveCount(0);
  expect(own).toEqual([]);

  await load.click();
  await expect(map(page)).toBeFocused();
  await expect.poll(() => own.length).toBeGreaterThan(0);
});

test('the settings show the default for the source of the tiles', async ({ page }) => {
  const chosen = page.locator('[data-setting="maps"] input:checked');
  await page.goto(at('settings'));
  await expect(chosen).toHaveValue('click');

  await useOwnTiles(page);
  await page.reload();
  await expect(chosen).toHaveValue('auto');
  expect(await page.evaluate(() => localStorage.getItem('openlitfass:settings'))).toBeNull();
});

test('beyond the area of own tiles there is the route only', async ({ page }) => {
  const own = await useOwnTiles(page, { ...OWN, area: { ...AREA, south: 51.18 } });

  await page.goto(EVENTS_PATH);
  await card(page, EVENTS.market).click();

  await expect(page.locator('#viewDetail').getByRole('link', { name: t('map.route') })).toBeVisible();
  await expect(map(page)).toHaveCount(0);
  expect(own).toEqual([]);
});

test('tiles of another server have no line, even with an area', async ({ page }) => {
  await serveTiles(page, OSM);
  await useOwnTiles(page, { ...OWN, tiles: 'https://tile.openstreetmap.org/{z}/{x}/{y}.png' });
  await page.goto(EVENTS_PATH);
  await card(page, EVENTS.market).click();
  await page.getByRole('button', { name: t('map.load') }).click();
  await expect(map(page)).toBeVisible();
  await expect(map(page).locator('.map-snippet__tiles img').first()).toBeAttached();
  await expect(map(page).locator('.map-snippet__edge')).toBeHidden();
});

for (const forcedColors of /** @type {const} */ (['none', 'active'])) {
  test(`a red line frames the area on the overview, forced colours ${forcedColors}`, async ({ page }) => {
    await page.emulateMedia({ forcedColors, reducedMotion: 'reduce' }); // measured at rest
    await page.setViewportSize({ width: 1920, height: 1080 });
    await useOwnTiles(page, { ...OWN, minZoom: 12 });
    await page.goto(at('places'));
    await expect(map(page)).toBeVisible();
    for (let i = 0; i < 6; i++) await zoomOut(page).click({ force: true });
    await expect(zoomOut(page)).toHaveAttribute('aria-disabled', 'true');

    const { line, size, colour, clip } = await edgeOf(page);
    expect(line.left).toBeGreaterThan(0);
    expect(line.top).toBeGreaterThan(0);
    expect(line.right).toBeLessThan(size.width);
    expect(line.bottom).toBeLessThan(size.height);
    expect(colour).toBe('rgb(193, 57, 43)');
    expect(clip).toBe('');
  });
}

// Answers both sets of tiles and lists what the page asked for.
async function serveBothSets(page, view) {
  const sets = { light: [], dark: [] };
  await useOwnTiles(page, view);
  await page.route(/\/tiles\/(dark\/)?\d/, (route) => {
    const url = route.request().url();
    sets[url.includes('/dark/') ? 'dark' : 'light'].push(url);
    return route.fulfill(image);
  });
  return sets;
}

test('in dark mode the dark tiles load, also when the visitor switches', async ({ page }) => {
  await page.emulateMedia({ colorScheme: 'dark' });
  const rings = [[[10.45, 51.14], [10.49, 51.14], [10.49, 51.18], [10.45, 51.18], [10.45, 51.14]]];
  await page.route('**/tiles/border.json', (route) => route.fulfill({ json: { relation: 1, rings } }));
  const sets = await serveBothSets(page, { ...OWN, darkTiles: 'tiles/dark/{z}/{x}/{y}.webp', border: 'tiles/border.json' });
  await page.goto(at('places'));
  await expect.poll(() => sets.dark.length).toBeGreaterThan(0);
  expect(sets.light).toEqual([]);
  await expect(map(page).locator('.map-snippet__border-line')).toHaveCSS('stroke', 'rgb(196, 181, 253)');
  await expect(map(page).locator('.map-snippet__tiles img').first()).toHaveCSS('filter', 'none');

  // The button of the page, then the system.
  await page.locator('#themeToggle').click();
  await expect.poll(() => sets.light.length).toBeGreaterThan(0);
  await expect(map(page).locator('.map-snippet__border-line')).toHaveCSS('stroke', 'rgb(91, 33, 182)');
  await expect(map(page).locator('.map-snippet__tiles img[src*=dark]')).toHaveCount(0);
  await page.locator('#themeToggle').click();
  await expect(map(page).locator('.map-snippet__tiles img[src*=dark]').first()).toBeAttached();
  await page.emulateMedia({ colorScheme: 'light' });
  await expect(map(page).locator('.map-snippet__tiles img[src*=dark]')).toHaveCount(0);
});

test('a site without dark tiles shows the light ones in dark mode', async ({ page }) => {
  await page.emulateMedia({ colorScheme: 'dark' });
  const sets = await serveBothSets(page, OWN);
  await page.goto(at('places'));
  await expect.poll(() => sets.light.length).toBeGreaterThan(0);
  expect(sets.dark).toEqual([]);
  await expect(map(page).locator('.map-snippet__tiles img').first()).not.toHaveCSS('filter', 'none');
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

// The layers of tiles, one per zoom level: level, scale and number of images.
const layersOf = (page) => map(page).locator('.map-snippet__level').evaluateAll((layers) => layers.map((layer) => ({
  level: Number(/(\d+)\/\d+\/\d+\.webp/.exec(layer.querySelector('img').src)[1]),
  scale: new DOMMatrix(getComputedStyle(layer).transform).a
})));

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

  test('a step of the zoom is animated and ends sharp on a whole level', async ({ page }) => {
    const scales = await map(page).evaluate(async (element) => {
      const seen = [];
      element.focus();
      element.dispatchEvent(new KeyboardEvent('keydown', { key: '-' }));
      const end = performance.now() + 600;
      while (performance.now() < end) {
        const layer = element.querySelector('.map-snippet__level');
        seen.push(new DOMMatrix(getComputedStyle(layer).transform).a);
        await new Promise(requestAnimationFrame);
      }
      return seen;
    });
    // The picture from before shrinks from its full size.
    expect(scales[0]).toBeGreaterThan(0.9);
    expect(scales.some((scale) => scale > 0.55 && scale < 0.95)).toBe(true);
    await expect.poll(() => layersOf(page)).toEqual([{ level: 15, scale: 1 }]);
  });

  test('without motion a step of the zoom is there at once', async ({ page }) => {
    await page.emulateMedia({ reducedMotion: 'reduce' });
    const scale = await map(page).evaluate((element) => {
      element.dispatchEvent(new KeyboardEvent('keydown', { key: '-' }));
      return new DOMMatrix(getComputedStyle(element.querySelector('.map-snippet__level:last-child')).transform).a;
    });
    expect(scale).toBe(1);
    await expect.poll(() => layersOf(page)).toEqual([{ level: 15, scale: 1 }]);
  });

  test('steps in quick succession add up', async ({ page }) => {
    await map(page).focus();
    for (let i = 0; i < 3; i++) await page.keyboard.press('-');
    await page.keyboard.press('+');
    await expect.poll(() => layersOf(page)).toEqual([{ level: 14, scale: 1 }]);
  });

  test('it ends at the edge of the area, with a line there', async ({ page }) => {
    await map(page).focus();
    for (const key of ['ArrowLeft', 'ArrowUp']) {
      for (let i = 0; i < 60; i++) await page.keyboard.press(key);
    }
    // The line around the area comes into view, with nothing of the map beyond it.
    const { line, clip } = await edgeOf(page);
    expect(Math.abs(line.left - 24)).toBeLessThanOrEqual(1);
    expect(Math.abs(line.top - 24)).toBeLessThanOrEqual(1);
    expect(clip).toContain('polygon');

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

// Real touch input: the browser decides itself what scrolls the page.
test.describe('with fingers', () => {
  test.use({ hasTouch: true, viewport: { width: 390, height: 700 } });
  test.skip(({ browserName }) => browserName !== 'chromium', 'only Chromium takes touch input with several fingers');

  // Moves every finger from its first to its last position, then lifts them.
  async function touch(page, fingers, beforeEnd = async () => {}) {
    const cdp = await page.context().newCDPSession(page);
    const send = (type, touchPoints) => cdp.send('Input.dispatchTouchEvent', { type, touchPoints });
    const at = (part) => fingers.map(([from, to], id) => ({ id, x: from.x + (to.x - from.x) * part, y: from.y + (to.y - from.y) * part }));
    await send('touchStart', at(0));
    for (let step = 1; step <= 10; step++) await send('touchMove', at(step / 10));
    await beforeEnd();
    await send('touchEnd', []);
  }

  async function openMap(page) {
    const paths = await useOwnTiles(page);
    await page.goto(EVENTS_PATH);
    await card(page, EVENTS.market).click();
    await expect.poll(() => paths.length).toBeGreaterThan(0);
    await map(page).evaluate((element) => {
      // Room to scroll, whatever the event has below its map.
      document.body.style.paddingBottom = '100vh';
      element.scrollIntoView({ block: 'center' });
    });
    const box = await map(page).boundingBox();
    return { paths, x: box.x + box.width / 2, y: box.y + box.height / 2 };
  }

  const hint = (page) => page.getByText(t('map.twoFingers'));

  test('one finger scrolls the page and shows a hint', async ({ page }) => {
    const { x, y } = await openMap(page);
    const before = { mark: await markOffset(page), scroll: await page.evaluate(() => window.scrollY) };
    await expect(hint(page)).toBeHidden();

    await touch(page, [[{ x, y: y + 60 }, { x, y: y - 90 }]]);

    await expect.poll(() => page.evaluate(() => window.scrollY)).toBeGreaterThan(before.scroll + 50);
    await expect(hint(page)).toBeVisible();
    expect(await markOffset(page)).toEqual(before.mark);
    await expect(hint(page)).toBeHidden();
  });

  test('two fingers move the map, the page stays', async ({ page }) => {
    const { x, y } = await openMap(page);
    const before = { mark: await markOffset(page), scroll: await page.evaluate(() => window.scrollY) };

    await touch(page, [[{ x: x - 40, y }, { x: x - 20, y: y - 50 }], [{ x: x + 40, y }, { x: x + 60, y: y - 50 }]]);

    const { x: left, y: top } = await markOffset(page);
    expect(Math.abs(left - before.mark.x - 20)).toBeLessThanOrEqual(8);
    expect(Math.abs(top - before.mark.y + 50)).toBeLessThanOrEqual(8);
    expect(await page.evaluate(() => window.scrollY)).toBe(before.scroll);
    await expect(hint(page)).toBeHidden();
  });

  test('two fingers closer together zoom out', async ({ page }) => {
    const { paths, x, y } = await openMap(page);
    await touch(page, [[{ x: x - 100, y }, { x: x - 45, y }], [{ x: x + 100, y }, { x: x + 45, y }]]);
    await expect.poll(() => paths.some((path) => path.startsWith('15/'))).toBe(true);
    expect(await page.evaluate(() => window.visualViewport.scale)).toBe(1);
  });

  test('the map follows two fingers and settles on the nearest level', async ({ page }) => {
    const { paths, x, y } = await openMap(page);
    const level = async () => (await layersOf(page))[0];

    // Closer together by a fifth: scaled, no other level is asked for, then back.
    await touch(page, [[{ x: x - 100, y }, { x: x - 80, y }], [{ x: x + 100, y }, { x: x + 80, y }]], async () => {
      const { level: shown, scale } = await level();
      expect(shown).toBe(16);
      expect(scale).toBeGreaterThan(0.75);
      expect(scale).toBeLessThan(0.9);
      expect(paths.every((path) => path.startsWith('16/'))).toBe(true);
    });
    await expect.poll(() => layersOf(page)).toEqual([{ level: 16, scale: 1 }]);

    // By a half: one level further out.
    await touch(page, [[{ x: x - 100, y }, { x: x - 50, y }], [{ x: x + 100, y }, { x: x + 50, y }]], async () => {
      const { level: shown, scale } = await level();
      expect(shown).toBe(16);
      expect(scale).toBeLessThan(0.6);
    });
    await expect.poll(() => layersOf(page)).toEqual([{ level: 15, scale: 1 }]);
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

test('own tiles fill the overview map on a wide screen, closer up they end with the area', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' }); // measured at rest
  const paths = await useOwnTiles(page, { ...OWN, minZoom: 12 });
  await page.setViewportSize({ width: 1920, height: 1080 });
  await page.goto(at('places'));
  await expect(map(page)).toBeVisible();
  for (let i = 0; i < 6; i++) await zoomOut(page).click({ force: true });
  await expect(zoomOut(page)).toHaveAttribute('aria-disabled', 'true');

  for (const zoom of [12, 13]) {
    if (zoom === 13) await zoomIn(page).click();
    await expect.poll(() => paths.some((path) => path.startsWith(`${zoom}/`))).toBe(true);
    const frame = await map(page).boundingBox();
    const tiles = await map(page).locator('.map-snippet__tiles img').evaluateAll((images) => images.map((tile) => {
      const { left, right, top, bottom } = tile.getBoundingClientRect();
      return { left, right, top, bottom };
    }));
    expect(Math.min(...tiles.map((tile) => tile.left))).toBeLessThanOrEqual(frame.x);
    expect(Math.max(...tiles.map((tile) => tile.right))).toBeGreaterThanOrEqual(frame.x + frame.width);
    expect(Math.min(...tiles.map((tile) => tile.top))).toBeLessThanOrEqual(frame.y);
    expect(Math.max(...tiles.map((tile) => tile.bottom))).toBeGreaterThanOrEqual(frame.y + frame.height);
  }

  await zoomIn(page).click();
  await expect.poll(() => paths.some((path) => path.startsWith('14/'))).toBe(true);
  const column = (/** @type {number} */ lon) => Math.floor((lon + 180) / 360 * 2 ** 14);
  const columns = paths.filter((path) => path.startsWith('14/')).map((path) => Number(path.split('/')[1]));
  expect(Math.min(...columns)).toBe(column(AREA.west));
  expect(Math.max(...columns)).toBe(column(AREA.east));
});

test('the border of a place is drawn dashed, below the marks', async ({ page }) => {
  const rings = [[[10.45, 51.14], [10.49, 51.14], [10.49, 51.18], [10.45, 51.18], [10.45, 51.14]]];
  await page.route('**/tiles/border.json', (route) => route.fulfill({ json: { relation: 1, rings } }));
  await useOwnTiles(page, { ...OWN, border: 'tiles/border.json' });
  await page.goto(at('places'));

  const line = map(page).locator('.map-snippet__border-line');
  await expect(line).toHaveAttribute('d', /^M.+Z$/);
  await expect(line).toHaveCSS('stroke', 'rgb(91, 33, 182)');
  await expect(line).toHaveCSS('stroke-dasharray', '8px, 5px');
  // A mark stays clickable.
  const point = map(page).locator('.places-map__point').first();
  const name = await point.getAttribute('title');
  await point.click();
  await expect(page.getByRole('heading', { level: 1, name })).toBeVisible();
});

test('a broken outline leaves the map as it is', async ({ page }) => {
  await page.route('**/tiles/border.json', (route) => route.fulfill({ body: '{', contentType: 'application/json' }));
  const paths = await useOwnTiles(page, { ...OWN, border: 'tiles/border.json' });
  await page.goto(at('places'));
  await expect.poll(() => paths.length).toBeGreaterThan(0);
  await expect(map(page).locator('.map-snippet__border-line')).not.toHaveAttribute('d', /./);
});
