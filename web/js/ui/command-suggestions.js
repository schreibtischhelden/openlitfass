/* openLitfass – suggestions for a command in the search field
   Offers what fits next while "/events category:sport" is typed: sections,
   filters, values with their number of events, and the command itself. What
   does not fit is named. How a command is read: lib/commands.js. */
import { t } from "../i18n.js";
import { ICON } from "../icons.js";
import { complete, completions, FILTER_KEYS, parseCommand, SECTIONS } from "../lib/commands.js";
import { periodRange } from "../lib/dates.js";
import { RADII_KM } from "../lib/distance.js";
import { toggleCategory } from "../lib/filter.js";
import { countMatching, currentRange, state, todayISO } from "../state.js";
import { canLocate } from "./near.js";

/** @typedef {import("../lib/commands.js").Command} Command */
/** @typedef {import("../lib/commands.js").Filters} Filters */
/** @typedef {import("../lib/commands.js").Grammar} Grammar */
/** @typedef {import("../lib/commands.js").Option} Option */
/** @typedef {import("../lib/commands.js").Problem} Problem */
/** @typedef {import("../lib/commands.js").Section} Section */
/** @typedef {import("./suggest.js").Entry} Entry */

/**
 * What a command changes.
 *
 * @typedef {object} CommandTargets
 * @property {(text: string) => void} type Puts the text into the field.
 * @property {(section: Section, filters: Filters) => void} run
 */

/**
 * The periods of a command as in the address, see lib/dates.js.
 *
 * @type {Record<import("../lib/commands.js").PeriodName, import("../lib/dates.js").Period>}
 */
export const COMMAND_PERIODS = { today: "tag", weekend: "wochenende", week: "zeitraum" };

/** @type {import("../lib/commands.js").Vocabulary[] | undefined} */
let vocabularies;

/** @returns {Grammar} */
function currentGrammar() {
  vocabularies ??= JSON.parse(document.getElementById("commands")?.textContent || "[]");
  return {
    vocabularies: /** @type {import("../lib/commands.js").Vocabulary[]} */ (vocabularies),
    sections: SECTIONS.filter((section) => section !== "places" || state.places.length > 0),
    keys: FILTER_KEYS.filter((key) => key !== "location" || canLocate()),
    radii: RADII_KM,
    // An event can have a category that categories.json does not know.
    categories: [...new Set([...state.categories.map((c) => c.name), ...state.groupMembers.keys(),
      ...state.events.map((ev) => ev.category)])].filter(Boolean)
  };
}

/**
 * The categories as the filter keeps them: a group stands for its members.
 *
 * @param {string[]} names
 * @returns {Set<string>}
 */
export function chosenCategories(names) {
  const chosen = new Set();
  for (const name of names) {
    toggleCategory(chosen, name, state.categoryGroup, (state.groupMembers.get(name) ?? []).map((c) => c.name));
  }
  return chosen;
}

/**
 * Upcoming events the filters leave.
 *
 * @param {Filters} filters
 * @param {{ from: string, to: string } | null} [range] Days without a named period; null: all.
 * @returns {number | undefined} undefined while the position is not known.
 */
function countOf({ radius, categories, attributes, period }, range = null) {
  const { origin } = state.near;
  if (radius && !origin) return undefined;
  return countMatching({
    search: "", searchField: "", categoriesOn: chosenCategories(categories), attrsOn: new Set(attributes),
    near: { ...state.near, radius, sort: false }
  }, period ? periodRange(COMMAND_PERIODS[period], "", todayISO()) : range);
}

/** @param {Problem} problem */
function problemText(problem) {
  if (problem.kind === "value") return t("command.unknownValue", { word: problem.word, key: problem.key });
  const { kind, word } = problem;
  if (kind === "section") return t("command.unknownSection", { word });
  if (kind === "noFilters") return t("command.noFilters", { word });
  if (kind === "key") return t("command.unknownFilter", { word });
  if (kind === "repeated") return t("command.repeated", { word });
  return t("command.noValue", { word });
}

// One line per language.
/**
 * @param {Option[]} options
 * @param {CommandTargets} targets
 * @param {Command} command
 * @returns {import("./suggest.js").Group[]}
 */
function sectionGroups(options, { type, run }, command) {
  return [...new Set(options.map((option) => option.lang))].map((lang) => ({
    label: "", isRow: true,
    entries: options.filter((option) => option.lang === lang).map(({ name, word }) => ({
      label: `/${word}`, lang,
      pick: () => (name === "events" ? type(complete(command, word)) : run(/** @type {Section} */ (name), command.filters))
    }))
  }));
}

/** @type {Record<import("../lib/commands.js").FilterKey, string[]>} */
const KEY_ICONS = { location: ICON.near, category: ICON.fallback, feature: ICON.ticket, period: ICON.calendar };

/**
 * @param {Command} command
 * @param {Option} option
 * @param {CommandTargets} targets
 * @returns {Entry}
 */
function filterEntry(command, { name, word, lang }, { type }) {
  const { open, filters } = command;
  const pick = () => type(complete(command, word));
  if (open.part !== "value") return { icon: KEY_ICONS[/** @type {import("../lib/commands.js").FilterKey} */ (name)], label: `${word}:`, lang, pick };
  const icon = KEY_ICONS[open.key];
  if (open.key === "category") {
    const category = String(name);
    return {
      icon: state.categoryIcons.get(category) || icon, label: category, isContent: true, pick,
      count: countOf({ ...filters, categories: [...filters.categories, category] })
    };
  }
  if (open.key === "location") return { icon, label: word, pick, count: countOf({ ...filters, radius: Number(name) }) };
  if (open.key === "period") {
    return { icon, label: word, lang, pick, count: countOf({ ...filters, period: /** @type {Filters["period"]} */ (name) }) };
  }
  const attribute = /** @type {import("../lib/filter.js").Attribute} */ (name);
  return { icon: ICON[attribute], label: word, lang, pick, count: countOf({ ...filters, attributes: [...filters.attributes, attribute] }) };
}

/**
 * @param {string} text A command, see isCommand.
 * @param {CommandTargets} targets
 * @param {{ isComplete?: boolean }} [options] isComplete: names what is
 *   wrong or missing in the last part as well.
 * @returns {import("./suggest.js").Group[]}
 */
export function commandSuggestions(text, targets, { isComplete = false } = {}) {
  const grammar = currentGrammar();
  const command = parseCommand(text, grammar);
  const whole = parseCommand(text, grammar, { isComplete: true });
  const problem = command.problem ?? (isComplete ? whole.problem : null);
  const groups = problem ? [{ label: "", hint: problemText(problem), entries: [] }] : [];
  const options = completions(command, grammar);
  if (command.open.part === "section") return [...groups, ...sectionGroups(options, targets, command)];
  const entries = options.map((option) => filterEntry(command, option, targets));
  if (command.open.part === "value" && command.open.key === "category") entries.sort((a, b) => (b.count ?? 0) - (a.count ?? 0));
  const show = {
    icon: ICON.search, label: t("command.show"), count: countOf(whole.filters, currentRange()),
    pick: () => targets.run("events", whole.filters)
  };
  return [...groups, { label: "", entries: whole.problem ? [] : [show] }, { label: "", entries }];
}

/**
 * Runs a command that fits.
 *
 * @param {string} text
 * @param {CommandTargets} targets
 * @returns {import("./suggest.js").Group[]} What to show instead when it does not fit, else empty.
 */
export function runCommand(text, targets) {
  const { section, filters, problem } = parseCommand(text, currentGrammar(), { isComplete: true });
  if (problem || !section) return commandSuggestions(text, targets, { isComplete: true });
  targets.run(section, filters);
  return [];
}
