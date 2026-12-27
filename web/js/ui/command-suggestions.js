/* openLitfass – suggestions for a command in the search field
   Offers what fits next while "/events category:sport" is typed: sections,
   filters, values with their number of events, and the command itself. What
   does not fit is named. How a command is read: lib/commands.js. */
import { t } from "../i18n.js";
import { ICON } from "../icons.js";
import { complete, completions, FILTER_KEYS, parseCommand, SECTION_KEYS, SECTIONS } from "../lib/commands.js";
import { namedRange } from "../lib/dates.js";
import { distanceKm, RADII_KM, validCoords } from "../lib/distance.js";
import { toggleCategory } from "../lib/filter.js";
import { openPlaces, withFeatures } from "../lib/places.js";
import { countMatching, currentRange, savedMatching, state, todayISO } from "../state.js";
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


/** @type {import("../lib/commands.js").Vocabulary[] | undefined} */
let vocabularies;

/** @returns {Grammar} */
function currentGrammar() {
  vocabularies ??= JSON.parse(document.getElementById("commands")?.textContent || "[]");
  return {
    vocabularies: /** @type {import("../lib/commands.js").Vocabulary[]} */ (vocabularies),
    sections: SECTIONS.filter((section) => section !== "places" || state.places.length > 0),
    keys: FILTER_KEYS.filter((key) => (key !== "location" || canLocate()) && (key !== "place" || state.places.length > 0)),
    radii: RADII_KM,
    // An event can have a category that categories.json does not know.
    categories: [...new Set([...state.categories.map((c) => c.name), ...state.groupMembers.keys(),
      ...state.events.map((ev) => ev.category)])].filter(Boolean),
    placeTypes: state.placeTypes.map((type) => type.name).filter((name) => state.places.some((place) => place.type === name)),
    places: state.places.map(({ id, name }) => ({ id, name }))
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
 * @param {Filters} filters
 * @returns {number} Places of the category with the features within the radius,
 *   open on the date.
 */
function placeCount({ radius, categories, attributes, date }) {
  const { origin } = state.near;
  const having = withFeatures(state.places, attributes);
  const open = date ? openPlaces(having, namedRange(date, todayISO()), state.holidays).open : having;
  return open.filter(({ type, lat, lon }) => {
    if (categories.length && type !== categories[0]) return false;
    const coords = validCoords(lat, lon);
    return !radius || Boolean(origin && coords && distanceKm(origin, coords) <= radius);
  }).length;
}

/**
 * What the filters leave: upcoming events, saved ones or places.
 *
 * @param {Section} section
 * @param {Filters} filters
 * @param {{ from: string, to: string } | null} [range] Days without a named date; null: all.
 * @returns {number | undefined} undefined while the position is not known.
 */
function countOf(section, filters, range = null) {
  const { radius, categories, attributes, date, place } = filters;
  if (radius && !state.near.origin) return undefined;
  if (section === "places") return placeCount(filters);
  const chosen = { categoriesOn: chosenCategories(categories), attrsOn: new Set(attributes) };
  if (section === "saved") return savedMatching({ ...chosen, radius, date }).events.length;
  return countMatching({
    ...chosen, search: "", searchField: "", placeFilter: place, near: { ...state.near, radius, sort: false }
  }, date ? namedRange(date, todayISO()) : range);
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
      pick: () => (SECTION_KEYS[/** @type {Section} */ (name)].length
        ? type(complete(command, word)) : run(/** @type {Section} */ (name), command.filters))
    }))
  }));
}

/** @type {Record<import("../lib/commands.js").FilterKey, string[]>} */
const KEY_ICONS = { location: ICON.near, category: ICON.fallback, feature: ICON.ticket, date: ICON.calendar, place: ICON.pin };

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
  const section = /** @type {Section} */ (command.section);
  const count = (/** @type {Partial<Filters>} */ more) => countOf(section, { ...filters, ...more });
  if (open.key === "category") {
    const category = String(name);
    const icons = section === "places" ? state.placeTypeIcons : state.categoryIcons;
    return {
      icon: icons.get(category) || icon, label: category, isContent: true, pick,
      count: count({ categories: [...filters.categories, category] })
    };
  }
  if (open.key === "place") {
    const id = String(name);
    return { icon, label: state.placeById.get(id)?.name ?? word, isContent: true, pick, count: count({ place: id }) };
  }
  if (open.key === "location") return { icon, label: word, pick, count: count({ radius: Number(name) }) };
  if (open.key === "date") return { icon, label: word, lang, pick, count: count({ date: /** @type {Filters["date"]} */ (name) }) };
  const attribute = /** @type {import("../lib/filter.js").Attribute} */ (name);
  return { icon: ICON[attribute], label: word, lang, pick, count: count({ attributes: [...filters.attributes, attribute] }) };
}

/** @param {Section} section */
function showLabel(section) {
  if (section === "saved") return t("command.showSaved");
  return section === "places" ? t("command.showPlaces") : t("command.show");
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
  const countsPlaces = command.section === "places";
  const entries = options.map((option) => ({ ...filterEntry(command, option, targets), countsPlaces }));
  const { open } = command;
  if (open.part === "value" && (open.key === "category" || open.key === "place")) entries.sort((a, b) => (b.count ?? 0) - (a.count ?? 0));
  const section = /** @type {Section} */ (command.section);
  const show = {
    icon: ICON.search, label: showLabel(section),
    count: countOf(section, whole.filters, section === "events" ? currentRange() : null),
    countsPlaces, pick: () => targets.run(section, whole.filters)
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
