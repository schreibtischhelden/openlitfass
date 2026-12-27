/* openLitfass – filter "In der Nähe"
   The browser asks for the position only when someone taps a radius or the
   sorting. It stays in the memory of this page (state.near); the distances
   are worked out here (lib/distance.js). */
import { t } from "../i18n.js";
import { ICON } from "../icons.js";
import { RADII_KM, validCoords } from "../lib/distance.js";
import { html, setHtml } from "../lib/html.js";
import { $, state } from "../state.js";
import { filterChip, setPressed } from "./markup.js";
import { toast } from "./toast.js";

const GEO_OPTIONS = { enableHighAccuracy: false, timeout: 15000, maximumAge: 5 * 60 * 1000 };
const PERMISSION_DENIED = 1;
const TIMEOUT = 3;

/** @returns {boolean} A page that embeds this one may block the position. */
export function canLocate() {
  // Not in TypeScript's DOM types: Chromium only, under either name.
  const { permissionsPolicy, featurePolicy } = /** @type {Document & Record<"permissionsPolicy" | "featurePolicy",
    { allowsFeature?: (feature: string) => boolean } | undefined>} */ (document);
  const policy = permissionsPolicy || featurePolicy;
  return !policy?.allowsFeature || policy.allowsFeature("geolocation");
}

/** Builds the chips; without permission for the position the group stays hidden. */
export function buildNearMenu() {
  if (!canLocate()) return;
  const radii = RADII_KM.map((km) => filterChip("near", String(km), t("near.radius", { km }), ICON.near));
  setHtml($("nearMenu"), html`${radii}${filterChip("near", "sort", t("near.sort"), ICON.sort)}`);
  $("fpNear").hidden = false;
}

/** Shows the state of the filter on its chips and in the hints, in the panel and in the places. */
export function syncNearMenu() {
  const { near } = state;
  const isOn = (/** @type {string | undefined} */ value) => {
    if (value === "places") return near.places;
    return value === "sort" ? near.sort : Number(value) === near.radius;
  };
  for (const chip of /** @type {NodeListOf<HTMLElement>} */ (document.querySelectorAll("[data-near]"))) {
    setPressed(chip, isOn(chip.dataset.near));
    // Not disabled: a disabled button loses the keyboard focus.
    chip.setAttribute("aria-disabled", String(near.locating));
  }
  const text = near.locating ? t("near.locating") : near.message;
  // In the places the privacy note comes with the choice: the page is short.
  showHint($("placeNearHint"), text || (near.places ? t("near.privacy") : ""));
  const menu = $("nearMenu");
  if (!menu.firstChild) return;
  menu.setAttribute("aria-busy", String(near.locating));
  showHint($("nearHint"), text || t("near.privacy"));
}

/**
 * @param {HTMLElement | null} hint
 * @param {string} text
 */
function showHint(hint, text) {
  if (!hint) return;
  hint.textContent = text;
  hint.classList.toggle("is-error", Boolean(state.near.message) && !state.near.locating);
}

/** @param {GeolocationPositionError | undefined} error */
function errorText(error) {
  if (error?.code === PERMISSION_DENIED) return t("near.denied");
  return error?.code === TIMEOUT ? t("near.timeout") : t("near.unavailable");
}

/** Switches the filter and asks for the position when it is needed. */
export class Near {
  #request = 0; // answers to an older request do not count
  #onChange;

  /** @param {() => void} onChange Called when the list has to be filtered again. */
  constructor(onChange) { this.#onChange = onChange; }

  /** @param {string} value A radius in km, "sort", or "places" to sort the list of places. */
  toggle(value) {
    const { near } = state;
    if (near.locating) return;
    const flag = value === "sort" || value === "places" ? value : null;
    const isOn = flag ? near[flag] : Number(value) === near.radius;
    const apply = () => {
      if (flag) near[flag] = !isOn;
      else near.radius = isOn ? 0 : Number(value);
      this.#onChange();
    };
    if (near.origin || isOn) apply();
    else this.#locate(apply);
  }

  /**
   * Runs what needs the position, once it is known.
   *
   * @param {() => void} apply
   */
  use(apply) {
    if (state.near.locating) return;
    const done = () => {
      apply();
      this.#onChange();
    };
    if (state.near.origin) done();
    else this.#locate(done);
  }

  /** Switches the filters off and forgets the position. */
  clear() {
    this.#request++;
    Object.assign(state.near, { radius: 0, sort: false, places: false, placeRadius: 0, origin: null, locating: false, message: "" });
    state.savedBy.radius = 0;
  }

  /** @param {string} message */
  #fail(message) {
    state.near.message = message;
    syncNearMenu();
    // After a command the filters may be closed.
    if (!["nearHint", "placeNearHint"].some((id) => $(id)?.getClientRects().length)) toast(message);
  }

  /** @param {() => void} done */
  #locate(done) {
    const { near } = state;
    near.message = "";
    if (!window.isSecureContext) { this.#fail(t("near.insecure")); return; }
    if (!navigator.geolocation) { this.#fail(t("near.unsupported")); return; }
    const request = ++this.#request;
    near.locating = true;
    syncNearMenu();
    navigator.geolocation.getCurrentPosition(({ coords }) => {
      if (request !== this.#request) return;
      near.locating = false;
      const origin = validCoords(coords.latitude, coords.longitude);
      if (!origin) { this.#fail(t("near.unavailable")); return; }
      near.origin = origin;
      done();
    }, (error) => {
      if (request !== this.#request) return;
      near.locating = false;
      this.#fail(errorText(error));
    }, GEO_OPTIONS);
  }
}
