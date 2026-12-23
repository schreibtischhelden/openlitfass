// Unit tests for lib/html.js. Run with `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import { escapeHtml, highlight, isExternal, linkify, safeUrl } from "./html.js";

test("escapeHtml escapes markup and both quotes", () => {
  assert.equal(escapeHtml(`<a href="x" title='y'>&</a>`), "&lt;a href=&quot;x&quot; title=&#39;y&#39;&gt;&amp;&lt;/a&gt;");
  assert.equal(escapeHtml(5), "5");
});

for (const url of [
  "https://example.org/a?b=c#d", "HTTP://example.org", "mailto:a@example.org?subject=x",
  "impressum.html", "../orte/", "/pfad", "#ueber", "?q=1", ""
]) {
  test(`safeUrl lets ${JSON.stringify(url)} through`, () => assert.equal(safeUrl(url), url));
}

for (const url of [
  "javascript:alert(1)", "JAVASCRIPT:alert(1)", "java\tscript:alert(1)", "java\nscript:alert(1)", "\u0001javascript:alert(1)",
  "data:text/html,x", "vbscript:x", "//evil.example/", "\\\\evil.example/", "/\\evil.example", "/\t/evil.example",
  "https://a@evil.example/", "https://a:b@evil.example/", "https:\\\\a@evil.example/", "https://"
]) {
  test(`safeUrl rejects ${JSON.stringify(url)}`, () => assert.equal(safeUrl(url), "#"));
}

test("safeUrl trims and handles missing values", () => {
  assert.equal(safeUrl("  https://example.org/ "), "https://example.org/");
  assert.equal(safeUrl(undefined), "");
});

test("isExternal compares origins", () => {
  const base = "https://example.org/kiez/";
  assert.equal(isExternal("impressum.html", base), false);
  assert.equal(isExternal("https://example.org/x", base), false);
  assert.equal(isExternal("https://other.example/", base), true);
  assert.equal(isExternal("mailto:a@example.org", base), true);
  assert.equal(isExternal("https://", base), false);
});

const link = (url) => `[${url}]`;
for (const [name, text, want] of [
  ["escapes the text around a link", "<b> https://a.example/x </b>", "&lt;b&gt; [https://a.example/x] &lt;/b&gt;"],
  ["keeps punctuation at the end out", "Siehe https://a.example/x?y=1.), ok", "Siehe [https://a.example/x?y=1].), ok"],
  ["keeps punctuation inside", "https://a.example/a,b.html", "[https://a.example/a,b.html]"],
  ["handles several links", "https://a.example https://b.example", "[https://a.example] [https://b.example]"],
  ["leaves other schemes alone", "javascript:alert(1)", "javascript:alert(1)"]
]) {
  test(`linkify ${name}`, () => assert.equal(linkify(text, link), want));
}

test("linkify takes linear time for long runs of punctuation", () => {
  const text = `https://a.example/${".".repeat(200_000)}x`;
  const start = performance.now();
  linkify(text, link);
  assert.ok(performance.now() - start < 1000); // was quadratic: about 40 s
});

test("highlight marks the first hit and escapes every part", () => {
  assert.equal(highlight("<Kino> Toni", " kino "), "&lt;<mark>Kino</mark>&gt; Toni");
  assert.equal(highlight("A & B", "x"), "A &amp; B");
  assert.equal(highlight("A & B", " "), "A &amp; B");
});
