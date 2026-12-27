/* openLitfass – the tile images of a map
   One layer per zoom level. A layer is scaled while the map is between two
   levels, and the one shown before stays below the new one until all images
   of that are there: the map never turns blank while it zooms. */
import { appendHtml, html } from "../lib/html.js";
import { tileUrl } from "../lib/map-source.js";
import { TILE_SIZE } from "../lib/map-tiles.js";

/** @typedef {import("../lib/map-tiles.js").Section} Section */
/**
 * @typedef {object} Layer
 * @property {HTMLElement} element
 * @property {{ x: number, y: number }} origin Tile at the corner of the element.
 * @property {Map<string, HTMLElement>} tiles
 * @property {Set<EventTarget | null>} loading
 */

export class TileLayers {
  #box;
  #source;
  #isDark = false;
  /** @type {Map<number, Layer>} */
  #layers = new Map();
  #level = 0;
  #isMoving = false;

  /**
   * @param {HTMLElement} box
   * @param {import("../lib/map-source.js").MapSource} source
   */
  constructor(box, source) {
    this.#box = box;
    this.#source = source;
  }

  /** The zoom level whose tiles were asked for last. */
  get level() { return this.#level; }

  /** @param {boolean} isDark Take the tiles for dark mode? */
  useDark(isDark) {
    if (isDark === this.#isDark) return;
    this.#isDark = isDark;
    this.#box.replaceChildren();
    this.#layers.clear();
  }

  /**
   * @param {Section} shown What the map shows, also between two levels.
   * @param {object} options
   * @param {number} options.level Whole zoom level of the tiles.
   * @param {ReturnType<typeof import("../lib/map-tiles.js").tilesOf>} options.tiles
   * @param {boolean} [options.isPinched] The tiles in place stay, whatever tiles says.
   * @param {boolean} [options.isMoving] More drawings follow at once.
   */
  draw(shown, { level, tiles, isPinched = false, isMoving = false }) {
    this.#isMoving = isMoving || isPinched;
    if (level !== this.#level) this.#leave();
    this.#level = level;
    this.#fill(level, tiles, isPinched);
    for (const [zoom, layer] of this.#layers) placeLayer(layer, zoom, shown);
    this.#dropOld();
  }

  // Below the next level stays the last one that is complete.
  #leave() {
    const last = this.#layers.get(this.#level);
    if (!last || this.#layers.size === 1) return;
    if (last.loading.size) this.#remove(this.#level);
    else for (const zoom of [...this.#layers.keys()]) if (zoom !== this.#level) this.#remove(zoom);
  }

  /** @param {number} zoom */
  #remove(zoom) {
    this.#layers.get(zoom)?.element.remove();
    this.#layers.delete(zoom);
  }

  #dropOld() {
    if (this.#isMoving || this.#layers.get(this.#level)?.loading.size) return;
    for (const zoom of [...this.#layers.keys()]) if (zoom !== this.#level) this.#remove(zoom);
  }

  // A tile that stays is not touched, so that the browser does not load it again.
  /**
   * @param {number} level
   * @param {ReturnType<typeof import("../lib/map-tiles.js").tilesOf>} tiles
   * @param {boolean} isPinched
   */
  #fill(level, tiles, isPinched) {
    let layer = this.#layers.get(level);
    if (!layer) {
      if (!tiles.length) return;
      appendHtml(this.#box, html`<div class="map-snippet__level"></div>`);
      const { column, row } = tiles[0];
      layer = { element: /** @type {HTMLElement} */ (this.#box.lastElementChild), origin: { x: column, y: row }, tiles: new Map(), loading: new Set() };
      this.#layers.set(level, layer);
    } else if (layer.element !== this.#box.lastElementChild) this.#box.append(layer.element);
    const wanted = new Set(tiles.map(({ key }) => key));
    for (const [key, tile] of layer.tiles) {
      if (isPinched || wanted.has(key)) continue;
      tile.remove();
      layer.tiles.delete(key);
      layer.loading.delete(tile);
    }
    for (const tile of tiles) if (!layer.tiles.has(tile.key)) this.#add(layer, tile);
  }

  /**
   * @param {Layer} layer
   * @param {ReturnType<typeof import("../lib/map-tiles.js").tilesOf>[number]} tile
   */
  #add(layer, { key, path, column, row }) {
    appendHtml(layer.element, html`<img src="${tileUrl(this.#source, path, this.#isDark)}" alt="" width="256" height="256" draggable="false"
      crossorigin="anonymous" referrerpolicy="strict-origin-when-cross-origin">`);
    const image = /** @type {HTMLImageElement} */ (layer.element.lastElementChild);
    image.style.left = `${(column - layer.origin.x) * TILE_SIZE}px`;
    image.style.top = `${(row - layer.origin.y) * TILE_SIZE}px`;
    layer.tiles.set(key, image);
    layer.loading.add(image);
    const done = () => { if (layer.loading.delete(image)) this.#dropOld(); };
    image.addEventListener("load", done);
    image.addEventListener("error", done);
  }
}

// On a whole level the images lie on whole pixels and stay sharp.
/**
 * @param {Layer} layer
 * @param {number} zoom Level of the layer.
 * @param {Section} shown
 */
function placeLayer({ element, origin }, zoom, shown) {
  const scale = 2 ** (shown.zoom - zoom);
  const [left, top] = [(origin.x * scale - shown.x) * TILE_SIZE, (origin.y * scale - shown.y) * TILE_SIZE];
  element.style.transform = scale === 1 ? `translate(${Math.round(left)}px, ${Math.round(top)}px)` : `translate(${left}px, ${top}px) scale(${scale})`;
}
