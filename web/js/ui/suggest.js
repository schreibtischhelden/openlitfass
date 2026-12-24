/* openLitfass – suggestions while typing in the search
   From two characters on: places (also single words of their names), types
   and events, with the number of upcoming events. Works as a combobox:
   arrows, Enter, Escape. */
import { t } from "../i18n.js";
import { ICON, svg } from "../icons.js";
import { highlight, html, setHtml } from "../lib/html.js";
import { nextIndex, suggest, suggestionIndex } from "../lib/search.js";
import { state, todayISO } from "../state.js";
import { contentLang } from "./markup.js";

/** @type {{ key: Suggestion["type"], label: string, icon: string[], max: number }[]} */
const TYPES = [
  { key: "place", label: t("search.place"), icon: ICON.pin, max: 4 },
  { key: "type", label: t("search.type"), icon: ICON.fallback, max: 2 },
  { key: "name", label: t("search.name"), icon: ICON.calendar, max: 4 }
];
const typeByKey = new Map(TYPES.map((type) => [type.key, type]));
// Time for a click to arrive after the input has lost the focus.
const CLOSE_DELAY_MS = 100;

/** @typedef {import("../lib/search.js").Suggestion} Suggestion */
/** @typedef {{ events: CalendarEvent[], today: string, names: import("../lib/search.js").SuggestionIndex }} Cache */

export class Suggest {
  #input;
  #list;
  #onPick;
  #onSubmit;
  #isOn;
  #items = /** @type {Suggestion[]} */ ([]);
  #active = -1;
  #index = /** @type {Cache | null} */ (null);

  /**
   * @param {HTMLInputElement} input
   * @param {HTMLElement} list
   * @param {{ onPick: (item: Suggestion) => void, onSubmit: () => void, isOn: () => boolean }} callbacks
   *   onSubmit runs on Enter, before a suggestion is picked; isOn tells
   *   whether the field searches the events.
   */
  constructor(input, list, { onPick, onSubmit, isOn }) {
    this.#input = input;
    this.#list = list;
    this.#onPick = onPick;
    this.#onSubmit = onSubmit;
    this.#isOn = isOn;
    // Without this the input would lose the focus and close the list before
    // the click arrives.
    list.addEventListener("mousedown", (e) => e.preventDefault());
    // click, not mousedown: moving away before letting go picks nothing.
    list.addEventListener("click", (e) => {
      const item = /** @type {HTMLElement | null} */ (/** @type {Element} */ (e.target).closest("[data-i]"));
      if (item) this.#onPick(this.#items[Number(item.dataset.i)]);
    });
    input.addEventListener("keydown", (e) => this.#onKey(e));
    input.addEventListener("focus", () => this.update());
    input.addEventListener("blur", () => setTimeout(() => this.close(), CLOSE_DELAY_MS));
  }

  /** Looks up suggestions for the current text. */
  update() {
    this.#items = this.#isOn() ? suggest(this.#currentIndex(), this.#input.value, TYPES) : [];
    this.#active = -1;
    this.#render();
  }

  /** Hides the list. */
  close() {
    this.#items = [];
    this.#active = -1;
    this.#render();
  }

  // Built with the first suggestion, valid until the data or the day changes.
  #currentIndex() {
    const today = todayISO();
    if (this.#index?.events !== state.events || this.#index.today !== today) {
      this.#index = { events: state.events, today, names: suggestionIndex(state.events, today) };
    }
    return /** @type {Cache} */ (this.#index).names;
  }

  /** @param {KeyboardEvent} e */
  #onKey(e) {
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      if (!this.#items.length) { this.update(); return; }
      e.preventDefault();
      this.#move(e.key === "ArrowDown" ? 1 : -1);
    } else if (e.key === "Enter") {
      this.#onSubmit();
      const item = this.#items[this.#active];
      if (!item) { this.close(); return; }
      e.preventDefault();
      this.#onPick(item);
    } else if (e.key === "Escape" && this.#items.length) {
      e.stopPropagation();
      this.close();
    }
  }

  /** @param {1 | -1} step */
  #move(step) {
    this.#active = nextIndex(this.#active, step, this.#items.length);
    this.#render();
    document.getElementById(`sg-${this.#active}`)?.scrollIntoView({ block: "nearest" });
  }

  #render() {
    const isOpen = this.#items.length > 0 && document.activeElement === this.#input;
    this.#list.hidden = !isOpen;
    this.#input.setAttribute("aria-expanded", String(isOpen));
    if (isOpen) setHtml(this.#list, html`${this.#items.map((item, i) => this.#itemHtml(item, i))}`);
    if (isOpen && this.#active >= 0) this.#input.setAttribute("aria-activedescendant", `sg-${this.#active}`);
    else this.#input.removeAttribute("aria-activedescendant");
  }

  /**
   * @param {Suggestion} item
   * @param {number} i
   */
  #itemHtml(item, i) {
    const { icon, label } = /** @type {typeof TYPES[number]} */ (typeByKey.get(item.type));
    const isActive = i === this.#active;
    return html`<li class="sg-item${isActive ? " is-active" : ""}" id="sg-${i}" role="option" data-i="${i}" aria-selected="${isActive}">
      ${svg(icon)}<span class="sg-label"${contentLang()}>${highlight(item.label, this.#input.value)}</span>
      <span class="sg-type">${label}</span>
      <span class="sg-count"><span aria-hidden="true">${item.count}</span><span class="sr-only">${t("list.eventCount", { count: item.count })}</span></span></li>`;
  }
}
