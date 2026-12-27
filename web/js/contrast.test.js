// Contrast of the default theme (../css/tokens.css) in light and dark mode,
// computed after WCAG 2.2: 4.5:1 for text (SC 1.4.3), 3:1 for components and
// graphics (SC 1.4.11). Run with `scripts/check.sh js`.
//
// A new colour role needs its pairs in PAIRS. A ground is a colour value or
// a selector: the background that the stylesheets give exactly that rule.
import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";

const TEXT = 4.5;
const COMPONENT = 3;

const PAGE = "var(--color-bg)";
const SURFACE = "var(--color-surface)";
const HEADER = "var(--color-primary)";
const RUNNING = ".event-card--running";
const ENDED = ".event-card--ended";
const CANCELLED = ".event-card--cancelled";
const CARDS = [SURFACE, RUNNING, ENDED, CANCELLED];
const SUGGESTION = ".sg-item:hover, .sg-item.is-active";
const INCLUDED = ".chip.is-implied";
// The map images that render-map.yml makes with the style colorful-dark, from
// dark to light: water, built-up land, park, minor street, main street.
const DARK_MAP = ["#0c1c2a", "#2b2826", "#383f1f", "#525252", "#695d2b"];

/** @type {[string, string[], number][]} Foreground, the grounds it appears on, minimum. */
const PAIRS = [
  ["--color-text", [PAGE, ...CARDS, SUGGESTION, INCLUDED], TEXT],
  ["--color-text-muted", [PAGE, ...CARDS], TEXT],
  ["--color-text-ended", [ENDED], TEXT],
  ["--color-primary-text", [PAGE, ...CARDS], TEXT],
  ["--color-accent-text", [PAGE, ...CARDS], TEXT],
  ["--color-on-accent", ["var(--color-accent)"], TEXT],
  ["--color-on-primary", [HEADER], TEXT],
  ["--accent-primary-text", ["var(--accent-primary)"], TEXT],
  ["--color-success-text-on-500", ["var(--color-success-500)"], TEXT],
  ["--color-warning-text-on-500", ["var(--color-warning-500)"], TEXT],
  ["--color-danger-text-on-500", ["var(--color-danger-500)"], TEXT],
  ["--color-on-danger-surface", ["var(--color-danger-surface)"], TEXT],
  ["--color-search-text", ["var(--color-search-bg)"], TEXT],
  ["--color-bg", ["var(--color-text)"], TEXT], // toast
  // Selected chips and buttons, focus ring, icons, map pin.
  ["--color-accent", [PAGE], COMPONENT], // line below the heading of today
  ["--accent-primary", [PAGE, SURFACE], COMPONENT],
  ["--color-text-muted", [SUGGESTION], COMPONENT],
  ["--focus-ring", [PAGE, ...CARDS], COMPONENT],
  ["--color-map-pin-outline", ["var(--accent-primary)", "var(--color-accent)"], COMPONENT],
  ["--color-map-edge", [PAGE], COMPONENT], // line around the area of a map
  ["--color-map-edge-on-dark", DARK_MAP, COMPONENT],
  ["--color-map-border", ["var(--color-map-border-halo)"], COMPONENT], // border of a place
  ["--color-map-border-on-dark", ["var(--color-map-border-halo-on-dark)", ...DARK_MAP], COMPONENT],
  ["--color-map-point-outline-on-dark", ["var(--color-accent)", ...DARK_MAP], COMPONENT],
  // Controls that cannot be used are exempt; they stay visible all the same.
  ["--color-disabled", [PAGE, SURFACE], COMPONENT],
];

const cssDir = path.join(import.meta.dirname, "..", "css");
const withoutComments = (/** @type {string} */ css) => css.replace(/\/\*[\s\S]*?\*\//g, "");
const sheets = Object.fromEntries(fs.readdirSync(cssDir).filter((file) => file.endsWith(".css"))
  .map((file) => [file, withoutComments(fs.readFileSync(path.join(cssDir, file), "utf8"))]));

// The declarations of every rule with exactly this selector.
function declarations(css, selector) {
  const wanted = selector.replace(/\s+/g, " ");
  return [...css.matchAll(/([^{};]+)\{([^{}]*)\}/g)]
    .filter(([, found]) => found.trim().replace(/\s+/g, " ") === wanted)
    .flatMap(([, , body]) => body.split(";").map((line) => line.trim()).filter(Boolean))
    .map((line) => [line.slice(0, line.indexOf(":")).trim(), line.slice(line.indexOf(":") + 1).trim()]);
}

const light = Object.fromEntries(declarations(sheets["tokens.css"], ":root"));
const systemDark = Object.fromEntries(declarations(sheets["tokens.css"], ':root:not([data-theme="light"])'));
const chosenDark = Object.fromEntries(declarations(sheets["tokens.css"], '[data-theme="dark"]'));
const MODES = { light, dark: { ...light, ...chosenDark } };

// "a, f(b, c)" → ["a", "f(b, c)"]
function splitArguments(text) {
  const parts = [""];
  let depth = 0;
  for (const char of text) {
    if (char === "(") depth++;
    if (char === ")") depth--;
    if (char === "," && depth === 0) parts.push("");
    else parts[parts.length - 1] += char;
  }
  return parts.map((part) => part.trim());
}

// A colour value as [red, green, blue, alpha], channels 0 to 255.
function colour(value, tokens) {
  const hex = /^#([0-9a-f]{6})$/i.exec(value);
  if (hex) return [0, 2, 4].map((i) => Number.parseInt(hex[1].slice(i, i + 2), 16)).concat(1);
  const call = /^([a-z-]+)\(([\s\S]*)\)$/.exec(value);
  if (call?.[1] === "var" && call[2] in tokens) return colour(tokens[call[2]], tokens);
  if (call?.[1] === "rgb") {
    const [red, green, blue, alpha = 1] = call[2].split(/[\s/]+/).map(Number);
    return [red, green, blue, alpha];
  }
  if (call?.[1] === "color-mix") {
    const [space, first, second] = splitArguments(call[2]);
    const share = /^(.*\S)\s+([\d.]+)%$/.exec(first);
    if (space === "in srgb" && share) {
      const [a, b] = [colour(share[1], tokens), colour(second, tokens)];
      return a.map((channel, i) => (channel * share[2] + b[i] * (100 - share[2])) / 100);
    }
  }
  throw new Error(`cannot compute the colour ${value}`);
}

// Only the search field is translucent; it lies on the header.
function over([red, green, blue, alpha], ground) {
  return [red, green, blue].map((channel, i) => channel * alpha + ground[i] * (1 - alpha));
}

function luminance(channels) {
  const [red, green, blue] = channels.map((channel) => channel / 255)
    .map((c) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
  return 0.2126 * red + 0.7152 * green + 0.0722 * blue;
}

function contrast(foreground, ground) {
  const [darker, lighter] = [luminance(foreground), luminance(ground)].sort((a, b) => a - b);
  return (lighter + 0.05) / (darker + 0.05);
}

function groundColour(ground, tokens) {
  const rule = () => Object.fromEntries(Object.values(sheets).flatMap((css) => declarations(css, ground)));
  const value = ground.startsWith(".") ? rule().background : ground;
  assert.ok(value, `no background in ${ground}`);
  return over(colour(value, tokens), colour(HEADER, tokens));
}

function ratios(tokens) {
  return PAIRS.flatMap(([token, grounds, min]) => grounds.map((ground) => {
    const on = groundColour(ground, tokens);
    return { pair: `${token} on ${ground}`, ratio: contrast(over(colour(`var(${token})`, tokens), on), on), min };
  }));
}

for (const [mode, tokens] of Object.entries(MODES)) {
  test(`the colour pairs of the default theme have enough contrast in ${mode} mode`, () => {
    const low = ratios(tokens).filter(({ ratio, min }) => ratio < min)
      .map(({ pair, ratio, min }) => `${pair}: ${ratio.toFixed(2)}, needs ${min}`);
    assert.deepEqual(low, []);
  });
}

test("the system's dark mode and the chosen one have the same colours", () => {
  assert.deepEqual(systemDark, chosenDark);
});

test("the contrast is computed as WCAG defines it", () => {
  assert.equal(contrast([0, 0, 0], [255, 255, 255]), 21);
  assert.equal(contrast(colour("#767676", {}), [255, 255, 255]).toFixed(2), "4.54");
  assert.deepEqual(colour("color-mix(in srgb, var(--a) 25%, #000000)", { "--a": "rgb(200 100 0 / 1)" }), [50, 25, 0, 1]);
  assert.deepEqual(over(colour("rgb(255 255 255 / 0.5)", {}), [0, 0, 0]), [127.5, 127.5, 127.5]);
});

// Opacity takes the contrast of a whole element down where no pair shows it.
test("no stylesheet fades content with opacity", () => {
  const faded = Object.entries(sheets).flatMap(([file, css]) =>
    [...css.matchAll(/opacity:\s*([\d.]+)/g)].filter(([, value]) => Number(value) !== 0).map(([rule]) => `${file}: ${rule}`));
  assert.deepEqual(faded, []);
});

test("text and icons take the accent from --color-accent-text", () => {
  const plain = Object.entries(sheets).flatMap(([file, css]) =>
    [...css.matchAll(/(?<![\w-])color:\s*var\(--color-accent(?:-500)?\)/g)].map(([rule]) => `${file}: ${rule}`));
  assert.deepEqual(plain, []);
});
