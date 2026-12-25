/* openLitfass – commands in the search field: "/events location:3km category:sport"
   Pure functions without DOM. A command is a section and, for the events,
   pairs of a filter and its value. The words come from the page (build-site
   takes them from the catalogues): those of the language of the instance and
   the English ones, whatever the language of the page. */
import { nameKey } from "./search.js";

/** @typedef {"events" | "places" | "saved" | "about" | "settings"} Section */
/** @typedef {"location" | "category" | "feature" | "period"} FilterKey */
/** @typedef {"today" | "weekend" | "week"} PeriodName */
/** @typedef {import("./filter.js").Attribute} Attribute */
/** @typedef {Section | FilterKey | Attribute | PeriodName} WordName */
/** @typedef {{ lang: string, words: Record<WordName, string> }} Vocabulary */

/**
 * What a command may say on this site.
 *
 * @typedef {object} Grammar
 * @property {Vocabulary[]} vocabularies That of the instance first.
 * @property {Section[]} sections
 * @property {FilterKey[]} keys
 * @property {number[]} radii In km.
 * @property {string[]} categories Names of the instance.
 */

/**
 * @typedef {object} Filters
 * @property {number} radius In km, 0 = any distance.
 * @property {string[]} categories
 * @property {Attribute[]} attributes
 * @property {PeriodName | ""} period
 */

/**
 * Why a command does not fit; word is the part as typed.
 *
 * @typedef {{ kind: "section" | "noFilters" | "key" | "repeated" | "noValue", word: string }
 *   | { kind: "value", word: string, key: string }} Problem
 */

/**
 * The part that is being typed; before is the text in front of it.
 *
 * @typedef {{ part: "section" | "key", typed: string, before: string }
 *   | { part: "value", typed: string, before: string, key: FilterKey }} Open
 */

/**
 * @typedef {object} Command
 * @property {Section | ""} section "" = unknown, or still being typed.
 * @property {Vocabulary[]} vocabularies That of the section first.
 * @property {Filters} filters
 * @property {FilterKey[]} used
 * @property {Problem | null} problem The first one.
 * @property {Open} open
 */

/** @typedef {{ name: string | number, word: string, lang: string }} Option lang: "" for names of the instance and numbers. */

/** @type {Section[]} */
export const SECTIONS = ["events", "places", "saved", "about", "settings"];
/** @type {FilterKey[]} */
export const FILTER_KEYS = ["location", "category", "feature", "period"];
/** @type {Attribute[]} */
const FEATURES = ["free", "family", "ticket", "registration"];
/** @type {PeriodName[]} */
const PERIODS = ["today", "weekend", "week"];

// Filters with a single value; the others can be given several times.
const SINGLE = new Set(["location", "period"]);

/**
 * @param {string} text
 * @returns {boolean} Whether it is a command rather than a search.
 */
export function isCommand(text) { return text.trimStart().startsWith("/"); }

// "über" is found as "uber" and as "ueber".
/** @param {string} text */
function spellings(text) {
  const written = text.normalize("NFC").toLowerCase().replaceAll("ä", "ae").replaceAll("ö", "oe").replaceAll("ü", "ue");
  return [nameKey(text), nameKey(written)];
}

/**
 * @param {string} word
 * @param {string} typed
 */
function isSame(word, typed) {
  const known = spellings(word);
  return spellings(typed).some((spelling) => known.includes(spelling));
}

/**
 * @param {string} word
 * @param {string} typed
 */
function isStart(word, typed) {
  const known = spellings(word);
  return spellings(typed).some((spelling) => known.some((one) => one.startsWith(spelling)));
}

/**
 * The form of a name in a command: without spaces, "Kinder & Familie" ->
 * "kinder-familie".
 *
 * @param {string} name
 */
function slug(name) {
  return name.toLowerCase().replace(/[^\p{L}\p{M}\p{N}]+/gu, "-").replace(/^-|-$/g, "") || name;
}

/**
 * @param {WordName[]} names
 * @param {Vocabulary[]} vocabularies
 * @returns {Option[]} All words of the first language, then of the next; the same word only once.
 */
function wordOptions(names, vocabularies) {
  /** @type {Option[]} */
  const options = [];
  for (const { lang, words } of vocabularies) {
    for (const name of names) {
      const word = words[name];
      if (word && !options.some((option) => option.word === word)) options.push({ name, word, lang });
    }
  }
  return options;
}

/**
 * @param {FilterKey} key
 * @param {Grammar} grammar
 * @param {Vocabulary[]} vocabularies
 * @returns {Option[]}
 */
function valueOptions(key, { radii, categories }, vocabularies) {
  if (key === "location") return radii.map((km) => ({ name: km, word: `${km}km`, lang: "" }));
  if (key === "category") return categories.map((name) => ({ name, word: slug(name), lang: "" }));
  return wordOptions(key === "feature" ? FEATURES : PERIODS, vocabularies);
}

/**
 * @param {FilterKey} key
 * @param {string} typed
 * @param {Option[]} options
 */
function findValue(key, typed, options) {
  // The unit may be left out.
  const wanted = key === "location" && /^\d+$/.test(typed) ? `${typed}km` : typed;
  return options.find(({ word }) => isSame(word, wanted));
}

/** @param {string} text Spaces around ":" and before "km" do not separate. */
function normalise(text) {
  return text.trimStart().replace(/^\/\s+/, "/").replace(/\s*:\s*/g, ":").replace(/(:\d+)\s+(?=km?(\s|$))/gi, "$1");
}

/** @param {Filters} filters @param {FilterKey} key @param {Option["name"]} value */
function addFilter(filters, key, value) {
  if (key === "location") filters.radius = /** @type {number} */ (value);
  else if (key === "period") filters.period = /** @type {PeriodName} */ (value);
  else {
    const chosen = /** @type {Option["name"][]} */ (key === "category" ? filters.categories : filters.attributes);
    if (!chosen.includes(value)) chosen.push(value);
  }
}

/**
 * Reads a command.
 *
 * @param {string} text Starts with "/", see isCommand.
 * @param {Grammar} grammar
 * @param {{ isComplete?: boolean }} [options] isComplete: nothing more is
 *   typed, so the last part counts like the others. Without it the last part
 *   is open: it is no filter yet, and only a problem when nothing starts
 *   like it.
 * @returns {Command}
 */
export function parseCommand(text, grammar, { isComplete = false } = {}) {
  const line = normalise(text);
  // A value in quotation marks may contain spaces.
  const parts = [...line.matchAll(/(?:"[^"]*"?|[^\s"])+/g)].map((m) => ({ word: m[0], at: m.index, end: m.index + m[0].length }));
  const [head, ...pairs] = parts;
  const last = parts[parts.length - 1];
  const isOpen = (/** @type {typeof head} */ part) => !isComplete && part === last && part.end === line.length;

  /** @type {Command} */
  const command = {
    section: "", vocabularies: grammar.vocabularies, used: [], problem: null,
    filters: { radius: 0, categories: [], attributes: [], period: "" },
    open: { part: "section", typed: head.word.slice(1), before: "" }
  };
  /** @param {Problem} problem */
  const report = (problem) => { command.problem ??= problem; };

  const typed = head.word.slice(1);
  const sections = wordOptions(grammar.sections, grammar.vocabularies);
  if (isOpen(head)) {
    if (!sections.some(({ word }) => isStart(word, typed))) report({ kind: "section", word: head.word });
    return command;
  }
  const section = sections.find(({ word }) => isSame(word, typed));
  if (!section) {
    report({ kind: "section", word: head.word });
    return command;
  }
  command.section = /** @type {Section} */ (section.name);
  if (command.section !== "events") {
    if (pairs.length) report({ kind: "noFilters", word: head.word });
    return command;
  }
  // The language of the section goes on with the filters.
  command.vocabularies = [...grammar.vocabularies].sort((a, b) => Number(b.lang === section.lang) - Number(a.lang === section.lang));
  command.open = { part: "key", typed: "", before: `${line.trimEnd()} ` };

  const keys = wordOptions(grammar.keys, command.vocabularies);
  for (const part of pairs) {
    const colon = part.word.indexOf(":");
    const keyWord = colon < 0 ? part.word : part.word.slice(0, colon);
    const value = colon < 0 ? "" : part.word.slice(colon + 1);
    const before = line.slice(0, part.at);
    if (isOpen(part) && colon < 0) {
      command.open = { part: "key", typed: keyWord, before };
      if (!keys.some(({ word }) => isStart(word, keyWord))) report({ kind: "key", word: keyWord });
      continue;
    }
    const key = /** @type {FilterKey | undefined} */ (keys.find(({ word }) => isSame(word, keyWord))?.name);
    if (!key) {
      report({ kind: "key", word: keyWord });
      continue;
    }
    if (SINGLE.has(key) && command.used.includes(key)) report({ kind: "repeated", word: keyWord });
    command.used.push(key);
    const options = valueOptions(key, grammar, command.vocabularies);
    if (isOpen(part)) {
      command.open = { part: "value", typed: value, before: `${before}${keyWord}:`, key };
      if (!options.some(({ word }) => isStart(word, value))) report({ kind: "value", word: value, key: keyWord });
      continue;
    }
    const found = findValue(key, value, options);
    if (found) addFilter(command.filters, key, found.name);
    else report(value ? { kind: "value", word: value, key: keyWord } : { kind: "noValue", word: keyWord });
  }
  return command;
}

/**
 * The words that fit the open part, all of them when none does. Sections come
 * in every language, filters and values in that of the section unless only
 * the other one fits. Values already chosen and filters that cannot be given
 * again are left out.
 *
 * @param {Command} command
 * @param {Grammar} grammar
 * @returns {Option[]}
 */
export function completions({ open, vocabularies, used, filters }, grammar) {
  const fitting = (/** @type {Option[]} */ options) => options.filter(({ word }) => isStart(word, open.typed));
  if (open.part === "section") {
    const all = wordOptions(grammar.sections, vocabularies);
    const found = fitting(all);
    return found.length ? found : all;
  }
  const chosen = /** @type {Option["name"][]} */ ([...filters.categories, ...filters.attributes]);
  const inLanguages = (/** @type {Vocabulary[]} */ spoken) => (open.part === "value"
    ? valueOptions(open.key, grammar, spoken).filter(({ name }) => !chosen.includes(name))
    : wordOptions(grammar.keys.filter((key) => !(SINGLE.has(key) && used.includes(key))), spoken));
  const own = inLanguages(vocabularies.slice(0, 1));
  return [fitting(own), fitting(inLanguages(vocabularies)), own].find((options) => options.length) ?? [];
}

/**
 * The command with a word in place of its open part.
 *
 * @param {Command} command
 * @param {string} word
 * @returns {string} Ends where the next part begins.
 */
export function complete({ open }, word) {
  if (open.part === "section") return `/${word} `;
  return `${open.before}${word}${open.part === "key" ? ":" : " "}`;
}
