/* openLitfass – a map that can be moved
   Plain images on the tile grid (lib/map-tiles.js), no library: drag with the
   mouse or two fingers, pinch, double-click, Ctrl + wheel, arrow keys, + and -,
   and two buttons, so that nothing needs a dragging movement. The wheel alone
   and one finger scroll the page. During a pinch the map follows the fingers,
   a step of the zoom is a short animation; at rest it is on a whole level. */
import { t } from "../i18n.js";
import { ICON, svg } from "../icons.js";
import { html } from "../lib/html.js";
import { borderPath, parseBorder } from "../lib/map-border.js";
import { edgeIn, isOverview, keepInside, movedBy, offsetIn, pinchedBy, sectionBetween, settled, tilesOf, zoomedTo } from "../lib/map-tiles.js";
import { TileLayers } from "./map-layers.js";
import { isDark, onSchemeChange } from "./theme.js";

/** @typedef {import("../lib/map-tiles.js").Section} Section */
/** @typedef {import("../lib/map-source.js").MapSource} MapSource */
/** @typedef {{ left: number, top: number }} Offset From the centre of the map in px. */

const KEY_STEP = 80;       // px per press of an arrow key
const DRAG_START = 5;      // px until a press becomes a drag
const ZOOM_TIME = 200;     // ms
const WHEEL_STEP = 40;     // px of the wheel per zoom level
const HINT_TIME = 2000;    // ms
const EDGE_ROOM = 24;      // px beyond the edge of the area, so that its line shows

/** @type {Record<string, [number, number]>} */
const ARROWS = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] };
/** @type {Record<string, number>} */
const ZOOM_KEYS = { "+": 1, "=": 1, "-": -1 };

let hints = 0;

function motionOk() { return !matchMedia("(prefers-reduced-motion: reduce)").matches; }

/** @type {Map<string, Promise<import("../lib/map-border.js").Rings | null>>} */
const borders = new Map();

// Once per page. Without the file or with a broken one there is no line.
/** @param {string} url */
function borderOf(url) {
  let border = borders.get(url);
  if (!border) {
    border = fetch(url).then((res) => res.ok ? res.json() : null).then(parseBorder).catch(() => null);
    borders.set(url, border);
  }
  return border;
}

/**
 * Markup of a map; MapView brings it to life.
 *
 * @param {string} label
 * @param {import("../lib/html.js").Html | import("../lib/html.js").Html[]} marks Elements at the
 *   points of the map, in the same order as the points of MapView.
 * @returns {import("../lib/html.js").Html}
 */
export function mapHtml(label, marks) {
  const hint = `mapHint${++hints}`;
  const button = (/** @type {number} */ step, /** @type {string} */ text, /** @type {string[]} */ icon) =>
    html`<button type="button" class="btn" data-zoom="${step}" aria-label="${text}" title="${text}">${svg(icon)}</button>`;
  return html`<div class="map-snippet__frame">
    <div class="map-snippet__map" role="application" tabindex="0" aria-label="${label}" aria-describedby="${hint}">
      <div class="map-snippet__tiles"></div><div class="map-snippet__edge" hidden></div>
      <svg class="map-snippet__border" aria-hidden="true"><path class="map-snippet__border-halo"/><path class="map-snippet__border-line"/></svg>
      <div class="map-snippet__marks" aria-hidden="true">${marks}</div></div>
    <div class="map-snippet__zoom">${button(1, t("map.zoomIn"), ICON.plus)}${button(-1, t("map.zoomOut"), ICON.minus)}</div>
    <p class="map-snippet__hint" aria-hidden="true">${t("map.twoFingers")}</p>
    <p class="sr-only" id="${hint}">${t("map.keys")}</p></div>`;
}

/** The map in a frame made by mapHtml. */
export class MapView {
  /** @type {WeakMap<Element, MapView>} */
  static #views = new WeakMap();
  static #isWatching = false;

  #map;
  #tileBox;
  #tiles;
  #edge;
  #borderPaths;
  /** @type {import("../lib/map-border.js").Rings | null} */
  #border = null;
  #marks;
  #buttons;
  #hint;
  #source;
  #area;
  #points;
  #start;
  /** @type {Section | null} At the end of a zoom; between two levels only during a pinch. */
  #section = null;
  /** @type {Section | null} What the map shows at this moment. */
  #shown = null;
  #wasMoved = false;
  /** @type {{ from: Section, since: number } | null} */
  #motion = null;
  #frame = 0;
  /** @type {Map<number, { x: number, y: number }>} */
  #pointers = new Map();
  #isDragging = false;
  #hadTwoFingers = false;
  #hintTimer = 0;
  #pinch = 0;
  /** @type {Offset} Between the two fingers. */
  #middle = { left: 0, top: 0 };
  #wheel = 0;

  /**
   * @param {Element} box Holds the markup of mapHtml.
   * @param {object} options
   * @param {MapSource} options.source
   * @param {import("../lib/map-tiles.js").Area | null} options.area
   * @param {import("../lib/distance.js").Coords[]} options.points Of the marks.
   * @param {(size: import("../lib/map-tiles.js").Size) => Section} options.start The section
   *   shown until the visitor moves the map.
   */
  constructor(box, { source, area, points, start }) {
    this.#map = /** @type {HTMLElement} */ (box.querySelector(".map-snippet__map"));
    this.#tileBox = /** @type {HTMLElement} */ (box.querySelector(".map-snippet__tiles"));
    this.#edge = /** @type {HTMLElement} */ (box.querySelector(".map-snippet__edge"));
    this.#borderPaths = [...box.querySelectorAll(".map-snippet__border path")];
    this.#marks = /** @type {HTMLElement[]} */ ([.../** @type {Element} */ (box.querySelector(".map-snippet__marks")).children]);
    this.#buttons = /** @type {HTMLElement[]} */ ([...box.querySelectorAll("[data-zoom]")]);
    this.#hint = /** @type {HTMLElement} */ (box.querySelector(".map-snippet__hint"));
    this.#source = source;
    this.#tiles = new TileLayers(this.#tileBox, source);
    this.#area = area;
    this.#points = points;
    this.#start = start;
    this.#bind();
    MapView.#views.set(this.#map, this);
    MapView.#watchScheme();
    // Runs at once and whenever the size of the map changes.
    new ResizeObserver(() => this.#draw()).observe(this.#map);
    if (source.border) void borderOf(source.border).then((border) => {
      this.#border = border;
      this.#draw();
    });
  }

  // One listener for all maps, which keeps none of them alive.
  static #watchScheme() {
    if (MapView.#isWatching) return;
    MapView.#isWatching = true;
    onSchemeChange(() => {
      for (const map of document.querySelectorAll(".map-snippet__map")) {
        const view = MapView.#views.get(map);
        if (view) view.#draw();
      }
    });
  }

  get #size() { return { width: this.#map.clientWidth, height: this.#map.clientHeight }; }

  #draw() {
    const { width, height } = this.#size;
    if (!width || !height) return; // the view is hidden
    const wanted = this.#wasMoved && this.#section ? this.#section : this.#start(this.#size);
    // Only the tiles of the site itself end with the area.
    const edgeArea = this.#source.isOwn ? this.#area : null;
    const section = keepInside(wanted, this.#size, this.#area, edgeArea ? EDGE_ROOM : 0);
    this.#section = section;
    this.#useScheme();
    const shown = this.#motion ? this.#onTheWay(this.#motion, section) : section;
    this.#shown = shown;
    this.#drawTiles(section, shown);
    if (edgeArea) this.#drawEdge(shown, edgeArea);
    if (this.#border) {
      const path = borderPath(shown, this.#size, this.#border);
      for (const line of this.#borderPaths) line.setAttribute("d", path);
    }
    for (const [i, mark] of this.#marks.entries()) place(mark, offsetIn(shown, this.#points[i]));
    for (const button of this.#buttons) {
      button.setAttribute("aria-disabled", String(!this.#canZoom(Number(button.dataset.zoom))));
    }
  }

  // On the overview the line is a frame in the map, closer up the map ends at it.
  /**
   * @param {Section} section
   * @param {import("../lib/map-tiles.js").Area} area
   */
  #drawEdge(section, area) {
    const { left, right, top, bottom } = edgeIn(section, this.#size, area);
    this.#edge.style.translate = `${left}px ${top}px`;
    this.#edge.style.width = `${right - left}px`;
    this.#edge.style.height = `${bottom - top}px`;
    this.#edge.hidden = false;
    this.#tileBox.style.clipPath = isOverview(section.zoom, this.#source.minZoom) ? "" :
      `polygon(${left}px ${top}px, ${right}px ${top}px, ${right}px ${bottom}px, ${left}px ${bottom}px)`;
  }

  // The dark tiles in dark mode, where the site has them. The lines and marks
  // on them have other colours (css/detail.css).
  #useScheme() {
    const wantsDark = Boolean(this.#source.darkTiles) && isDark();
    this.#map.dataset.tiles = wantsDark ? "dark" : "light";
    this.#tiles.useDark(wantsDark);
  }

  /**
   * @param {Section} section
   * @param {Section} shown
   */
  #drawTiles(section, shown) {
    const { width, height } = this.#size;
    const { minZoom } = this.#source;
    if (Number.isInteger(section.zoom)) {
      const tiles = tilesOf(section, width, height, this.#area, minZoom);
      this.#tiles.draw(shown, { level: section.zoom, tiles, isMoving: Boolean(this.#motion) });
      return;
    }
    // Between two levels the tiles in place are scaled. Others of their level
    // load only while it is the nearest one: further out it needs many more.
    const { level } = this.#tiles;
    const scale = 2 ** (section.zoom - level);
    const tiles = Math.round(section.zoom) === level ?
      tilesOf(zoomedTo(section, level), width / scale, height / scale, this.#area, minZoom) : [];
    this.#tiles.draw(shown, { level, tiles, isPinched: true });
  }

  /**
   * @param {{ from: Section, since: number }} motion
   * @param {Section} to
   * @returns {Section}
   */
  #onTheWay({ from, since }, to) {
    const part = Math.min(1, (performance.now() - since) / ZOOM_TIME);
    if (part === 1) {
      this.#motion = null;
      return to;
    }
    cancelAnimationFrame(this.#frame); // a drawing in between has asked for one
    this.#frame = requestAnimationFrame(() => this.#draw());
    return sectionBetween(from, to, 1 - (1 - part) ** 2); // slower towards the end
  }

  /** @param {Section} section */
  #show(section) {
    this.#wasMoved = true;
    this.#section = section;
    this.#motion = null;
    this.#draw();
  }

  // The section holds at once, only the picture follows: a further step in the
  // meantime starts from the new one.
  /** @param {Section} section On a whole level. */
  #zoomTo(section) {
    const from = this.#shown;
    this.#wasMoved = true;
    this.#section = section;
    this.#motion = from && motionOk() ? { from, since: performance.now() } : null;
    this.#draw();
  }

  /**
   * @param {number} left
   * @param {number} top
   */
  #moveBy(left, top) {
    if (this.#section) this.#show(movedBy(this.#section, left, top));
  }

  /** @param {number} step */
  #canZoom(step) {
    const zoom = Math.round(this.#section?.zoom ?? 0) + step;
    return zoom >= this.#source.minZoom && zoom <= this.#source.maxZoom;
  }

  /**
   * @param {number} step
   * @param {Offset} [at] This spot stays where it is.
   */
  #zoomBy(step, at) {
    if (this.#section && this.#canZoom(step)) this.#zoomTo(zoomedTo(this.#section, Math.round(this.#section.zoom) + step, at));
  }

  /**
   * @param {{ x: number, y: number }} point In the window.
   * @returns {Offset}
   */
  #offsetOf({ x, y }) {
    const box = this.#map.getBoundingClientRect();
    return { left: x - box.left - box.width / 2, top: y - box.top - box.height / 2 };
  }

  #bind() {
    const map = this.#map;
    map.addEventListener("keydown", (e) => this.#onKey(e));
    map.addEventListener("dblclick", (e) => this.#zoomBy(e.shiftKey ? -1 : 1, this.#offsetOf(e)));
    map.addEventListener("wheel", (e) => this.#onWheel(e), { passive: false });
    map.addEventListener("pointerdown", (e) => this.#onDown(e));
    map.addEventListener("pointermove", (e) => this.#onMove(e));
    for (const type of /** @type {const} */ (["pointerup", "pointercancel"])) map.addEventListener(type, (e) => this.#onUp(e));
    // The end of a drag is no click on the mark below the pointer.
    map.addEventListener("click", (e) => {
      if (!this.#isDragging) return;
      e.preventDefault();
      e.stopPropagation();
    }, { capture: true });
    map.addEventListener("dragstart", (e) => e.preventDefault());
    // The views page by swiping (swipe.js).
    map.addEventListener("touchstart", (e) => e.stopPropagation(), { passive: true });
    // One finger scrolls the page (touch-action), two must not.
    for (const type of /** @type {const} */ (["touchstart", "touchmove"])) {
      map.addEventListener(type, (e) => { if (e.touches.length > 1 && e.cancelable) e.preventDefault(); }, { passive: false });
    }
    for (const button of this.#buttons) button.addEventListener("click", () => this.#zoomBy(Number(button.dataset.zoom)));
  }

  /** @param {KeyboardEvent} e */
  #onKey(e) {
    if (e.ctrlKey || e.metaKey || e.altKey) return;
    if (Object.hasOwn(ARROWS, e.key)) {
      const [x, y] = ARROWS[e.key];
      this.#moveBy(x * KEY_STEP, y * KEY_STEP);
    } else if (Object.hasOwn(ZOOM_KEYS, e.key)) this.#zoomBy(ZOOM_KEYS[e.key]);
    else return;
    e.preventDefault();
    e.stopPropagation(); // the arrow keys also page
  }

  // With Ctrl, which is also how a browser reports two fingers on a touchpad.
  /** @param {WheelEvent} e */
  #onWheel(e) {
    if (!e.ctrlKey && !e.metaKey) return;
    e.preventDefault();
    this.#wheel += e.deltaY;
    if (Math.abs(this.#wheel) < WHEEL_STEP) return;
    this.#zoomBy(this.#wheel < 0 ? 1 : -1, this.#offsetOf(e));
    this.#wheel = 0;
  }

  /** @param {PointerEvent} e */
  #onDown(e) {
    if (e.button !== 0) return;
    if (!this.#pointers.size) this.#isDragging = this.#hadTwoFingers = false;
    this.#pointers.set(e.pointerId, { x: e.clientX, y: e.clientY });
    if (this.#pointers.size > 1) this.#hadTwoFingers = true;
    this.#pinch = this.#spread();
  }

  /** @returns {number} Distance of two fingers in px, else 0. */
  #spread() {
    const [a, b] = this.#pointers.values();
    return a && b ? Math.hypot(a.x - b.x, a.y - b.y) : 0;
  }

  /** @param {PointerEvent} e */
  #onMove(e) {
    const last = this.#pointers.get(e.pointerId);
    if (!last) return;
    if (!e.buttons) { // released outside the map
      this.#onUp(e);
      return;
    }
    const now = { x: e.clientX, y: e.clientY };
    if (!this.#isDragging) {
      if (Math.hypot(now.x - last.x, now.y - last.y) < DRAG_START) return;
      if (this.#isOneFinger(e)) {
        this.#showHint();
        return;
      }
      this.#isDragging = true;
      // Only now: a captured pointer would not click on a mark.
      for (const id of this.#pointers.keys()) this.#map.setPointerCapture(id);
    }
    this.#pointers.set(e.pointerId, now);
    if (this.#isOneFinger(e)) return; // the other one was lifted
    // Each of two fingers moves the point between them by half.
    const [left, top] = [(last.x - now.x) / this.#pointers.size, (last.y - now.y) / this.#pointers.size];
    if (this.#pinch) this.#followFingers(left, top);
    else this.#moveBy(left, top);
  }

  /**
   * @param {number} left
   * @param {number} top
   */
  #followFingers(left, top) {
    const spread = this.#spread();
    const section = this.#shown; // also in the middle of an animation
    if (!spread || !section) return;
    const [a, b] = this.#pointers.values();
    this.#middle = this.#offsetOf({ x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 });
    this.#show(pinchedBy(movedBy(section, left, top), spread / this.#pinch, this.#source, this.#middle));
    this.#pinch = spread;
  }

  /** @param {PointerEvent} e */
  #isOneFinger(e) { return e.pointerType !== "mouse" && this.#pointers.size === 1; }

  #showHint() {
    if (this.#hadTwoFingers) return;
    this.#hint.classList.add("is-shown");
    clearTimeout(this.#hintTimer);
    this.#hintTimer = window.setTimeout(() => this.#hint.classList.remove("is-shown"), HINT_TIME);
  }

  /** @param {PointerEvent} e */
  #onUp(e) {
    // The browser cancels a finger when it starts to scroll the page with it.
    if (e.type === "pointercancel" && this.#pointers.has(e.pointerId) && this.#isOneFinger(e)) this.#showHint();
    this.#pointers.delete(e.pointerId);
    this.#pinch = 0;
    if (this.#section && !Number.isInteger(this.#section.zoom)) this.#zoomTo(settled(this.#section, this.#middle));
  }
}

// Not as a style attribute: the Content-Security-Policy blocks those.
/**
 * @param {HTMLElement} element
 * @param {Offset} offset
 */
function place(element, { left, top }) {
  element.style.left = `${left}px`;
  element.style.top = `${top}px`;
}
