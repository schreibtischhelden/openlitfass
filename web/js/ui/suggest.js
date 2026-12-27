/* openLitfass – list of suggestions below the search field
   Works as a combobox: arrows, Enter, Escape. What it offers comes from its
   source, as groups of entries; every entry brings what happens when it is
   picked. See event-suggestions.js for the source of the event search. */
import { t } from "../i18n.js";
import { svg } from "../icons.js";
import { highlight, html, setHtml } from "../lib/html.js";
import { nextIndex } from "../lib/search.js";
import { contentLang } from "./markup.js";

// Time for a click to arrive after the input has lost the focus.
const CLOSE_DELAY_MS = 100;

/**
 * @typedef {object} Entry
 * @property {string[]} [icon]
 * @property {string} label
 * @property {boolean} [isContent] The label is text of the instance: gets its
 *   language and marks the typed text.
 * @property {string} [lang] Language of a label that is neither text of the
 *   page nor of the instance; "" for content in the language of the page.
 * @property {number} [count] Number of events, shown at the end of the line.
 * @property {boolean} [countsPlaces] The count is one of places, not of events.
 * @property {() => void} pick Runs when the entry is picked; the list is
 *   closed by then.
 */
/**
 * label: heading, "" for none; hint: text above the entries, also announced;
 * isRow: the entries next to each other.
 *
 * @typedef {{ label: string, entries: Entry[], hint?: string, isRow?: boolean }} Group
 */
/** @typedef {(text: string) => Group[]} Source Suggestions for the text of the field. */

export class Suggest {
  #input;
  #list;
  #source;
  #hint;
  #onSubmit;
  #onEnter;
  #groups = /** @type {Group[]} */ ([]);
  #entries = /** @type {Entry[]} */ ([]); // of all groups, in the order shown
  #active = -1;

  /**
   * @param {HTMLInputElement} input
   * @param {HTMLElement} list
   * @param {{ source: Source, hint: HTMLElement, onSubmit: () => void, onEnter: Source }} options
   *   hint announces the hint of a group. onSubmit runs on Enter, before a
   *   suggestion is picked; onEnter then runs without a chosen one and returns
   *   what the list shows next, nothing to close it.
   */
  constructor(input, list, { source, hint, onSubmit, onEnter }) {
    this.#input = input;
    this.#list = list;
    this.#source = source;
    this.#hint = hint;
    this.#onSubmit = onSubmit;
    this.#onEnter = onEnter;
    // Without this the input would lose the focus and close the list before
    // the click arrives.
    list.addEventListener("mousedown", (e) => e.preventDefault());
    // click, not mousedown: moving away before letting go picks nothing.
    list.addEventListener("click", (e) => {
      const item = /** @type {HTMLElement | null} */ (/** @type {Element} */ (e.target).closest("[data-i]"));
      if (item) this.#pick(this.#entries[Number(item.dataset.i)]);
    });
    input.addEventListener("keydown", (e) => this.#onKey(e));
    input.addEventListener("focus", () => this.update());
    input.addEventListener("blur", () => setTimeout(() => this.close(), CLOSE_DELAY_MS));
  }

  /** Looks up suggestions for the current text. */
  update() { this.#show(this.#source(this.#input.value)); }

  /** Hides the list. */
  close() { this.#show([]); }

  /** @param {Group[]} groups */
  #show(groups) {
    this.#groups = groups.filter((group) => group.entries.length || group.hint);
    this.#entries = this.#groups.flatMap((group) => group.entries);
    this.#active = -1;
    this.#hint.textContent = groups.find((group) => group.hint)?.hint ?? "";
    this.#render();
  }

  /** @param {Entry} entry */
  #pick(entry) {
    this.close();
    entry.pick();
  }

  /** @param {KeyboardEvent} e */
  #onKey(e) {
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      if (!this.#entries.length) { this.update(); return; }
      e.preventDefault();
      this.#move(e.key === "ArrowDown" ? 1 : -1);
    } else if (e.key === "Enter") {
      this.#onSubmit();
      const entry = this.#entries[this.#active];
      if (!entry) { this.#show(this.#onEnter(this.#input.value)); return; }
      e.preventDefault();
      this.#pick(entry);
    } else if (e.key === "Escape" && this.#entries.length) {
      e.stopPropagation();
      this.close();
    }
  }

  /** @param {1 | -1} step */
  #move(step) {
    this.#active = nextIndex(this.#active, step, this.#entries.length);
    this.#render();
    document.getElementById(`sg-${this.#active}`)?.scrollIntoView({ block: "nearest" });
  }

  #render() {
    const isOpen = this.#entries.length > 0 && document.activeElement === this.#input;
    this.#list.hidden = !isOpen;
    this.#input.setAttribute("aria-expanded", String(isOpen));
    if (isOpen) {
      let i = 0;
      setHtml(this.#list, html`${this.#groups.map((group, g) => {
        const items = group.entries.map((entry) => this.#itemHtml(entry, i++));
        // Read out by the region of its own: a text is no option of a list.
        if (group.hint) return html`<p class="sg-hint" aria-hidden="true">${group.hint}</p>`;
        return group.label
          ? html`<div class="sg-group" role="group" aria-labelledby="sg-group-${g}">
              <div class="sg-heading" id="sg-group-${g}" role="presentation">${group.label}</div>${items}</div>`
          : html`<div class="sg-group${group.isRow ? " sg-group--row" : ""}" role="presentation">${items}</div>`;
      })}`);
    }
    if (isOpen && this.#active >= 0) this.#input.setAttribute("aria-activedescendant", `sg-${this.#active}`);
    else this.#input.removeAttribute("aria-activedescendant");
  }

  /**
   * @param {Entry} entry
   * @param {number} i
   */
  #itemHtml({ icon, label, isContent, lang, count, countsPlaces }, i) {
    const language = lang ? html` lang="${lang}"` : "";
    const isActive = i === this.#active;
    return html`<div class="sg-item${isActive ? " is-active" : ""}" id="sg-${i}" role="option" data-i="${i}" aria-selected="${isActive}">
      ${icon ? svg(icon) : ""}<span class="sg-label"${isContent ? contentLang(lang) : language}>${isContent ? highlight(label, this.#input.value) : label}</span>${
        count !== undefined ? html` <span class="sg-count"><span aria-hidden="true">${count}</span><span class="sr-only">${countsPlaces ? t("place.count", { count }) : t("list.eventCount", { count })}</span></span>` : ""}</div>`;
  }
}
