// Unit tests for lib/html.js. Run with `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import { appendHtml, fillHtml, highlight, html, isExternal, joinHtml, linkify, replaceHtml, safeUrl, setHtml } from "./html.js";


for (const [name, markup, want] of [
  ["escapes text", html`<p>${"<img src=x onerror=alert(1)>"} & more</p>`, "<p>&lt;img src=x onerror=alert(1)&gt; & more</p>"],
  ["escapes markup and both quotes", html`${`<a href="x" title='y'>&</a>`}`, "&lt;a href=&quot;x&quot; title=&#39;y&#39;&gt;&amp;&lt;/a&gt;"],
  ["keeps a double-quoted attribute closed", html`<a title="${`" onclick="alert(1)`}">x</a>`, `<a title="&quot; onclick=&quot;alert(1)">x</a>`],
  ["keeps a single-quoted attribute closed", html`<a title='${"' onclick='alert(1)"}'>x</a>`, "<a title='&#39; onclick=&#39;alert(1)'>x</a>"],
  ["escapes a value that is already escaped once more", html`${"&lt;"}`, "&amp;lt;"],
  ["inserts nested results as they are", html`<ul>${html`<li>${"<b>"}</li>`}</ul>`, "<ul><li>&lt;b&gt;</li></ul>"],
  ["joins arrays item by item", html`${[html`<i>1</i>`, "<b>", 2]}`, "<i>1</i>&lt;b&gt;2"],
  ["joins nested arrays", html`${[["<"], [[html`<br>`]]]}`, "&lt;<br>"],
  ["renders an empty array as nothing", html`<p>${[]}</p>`, "<p></p>"],
  ["renders null and undefined as nothing", html`<p>${null}${undefined}${[null]}</p>`, "<p></p>"],
  ["renders numbers and booleans as text", html`${0} ${-1.5} ${false} ${true}`, "0 -1.5 false true"],
  ["escapes the text of objects", html`${{ toString: () => "<b>" }}`, "&lt;b&gt;"],
  ["inserts replacement patterns in values unchanged", html`${"$1$`"}`, "$1$`"]
]) {
  test(`html ${name}`, () => assert.equal(String(markup), want));
}

test("html rejects an attribute without quotes", () => {
  assert.throws(() => html`<a href=${"x onclick=alert(1)"}>x</a>`, TypeError);
});

test("JSON data cannot pass as markup", () => {
  const real = html`<b>`;
  const forged = [
    JSON.parse(JSON.stringify(real)),
    JSON.parse('{"text":"<b>","#text":"<b>","html":"<b>"}'),
    JSON.parse('{"__proto__":{"text":"<b>"},"constructor":{"name":"Markup"}}')
  ];
  for (const value of forged) {
    assert.doesNotMatch(String(html`${value}`), /</);
    assert.throws(() => setHtml({}, value), TypeError);
  }
});

test("fillHtml puts markup into a text and escapes the rest", () => {
  const link = html`<a href="#x">x</a>`;
  assert.equal(String(fillHtml("<© {link} & {name}", { link, name: "<b>" })), `&lt;© <a href="#x">x</a> &amp; &lt;b&gt;`);
  assert.equal(String(fillHtml("{unknown} {toString}", {})), "{unknown} {toString}");
});

test("joinHtml puts the separator only between the parts", () => {
  assert.equal(String(joinHtml(["<", html`<br>`, "b"], " & ")), "&lt; &amp; <br> &amp; b");
  assert.equal(String(joinHtml(["a"], " · ")), "a");
  assert.equal(String(joinHtml([], " · ")), "");
});

test("setHtml, appendHtml and replaceHtml take only markup", () => {
  // Arrange
  const added = [];
  const element = { innerHTML: "old", outerHTML: "old", insertAdjacentHTML: (...args) => added.push(args) };

  // Act
  setHtml(element, html`<p>${"<"}</p>`);
  appendHtml(element, html`<br>`);
  replaceHtml(element, html`<hr>`);

  // Assert
  assert.equal(element.innerHTML, "<p>&lt;</p>");
  assert.deepEqual(added, [["beforeend", "<br>"]]);
  assert.equal(element.outerHTML, "<hr>");
  for (const value of ["<p>", undefined, [html`<p>`]]) {
    assert.throws(() => setHtml(element, value), TypeError);
    assert.throws(() => appendHtml(element, value), TypeError);
    assert.throws(() => replaceHtml(element, value), TypeError);
  }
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

const link = (url) => html`<a href="${url}">`;
for (const [name, text, want, toLink = link] of [
  ["escapes the text around a link", "<b> https://a.example/x </b>", "&lt;b&gt; <a href=\"https://a.example/x\"> &lt;/b&gt;"],
  ["keeps punctuation at the end out", "Siehe https://a.example/x?y=1.), ok", "Siehe <a href=\"https://a.example/x?y=1\">.), ok"],
  ["keeps punctuation inside", "https://a.example/a,b.html", "<a href=\"https://a.example/a,b.html\">"],
  ["handles several links", "https://a.example https://b.example", "<a href=\"https://a.example\"> <a href=\"https://b.example\">"],
  ["escapes a link given as a string", "https://a.example", "&lt;a&gt;", () => "<a>"],
  ["leaves other schemes alone", "javascript:alert(1)", "javascript:alert(1)"]
]) {
  test(`linkify ${name}`, () => assert.equal(String(linkify(text, toLink)), want));
}

test("linkify takes linear time for long runs of punctuation", () => {
  const text = `https://a.example/${".".repeat(200_000)}x`;
  const start = performance.now();
  linkify(text, link);
  assert.ok(performance.now() - start < 1000); // was quadratic: about 40 s
});

test("highlight marks the first hit and escapes every part", () => {
  assert.equal(String(highlight("<Kino> Toni", " kino ")), "&lt;<mark>Kino</mark>&gt; Toni");
  assert.equal(String(highlight("A & B", "x")), "A &amp; B");
  assert.equal(String(highlight("A & B", " ")), "A &amp; B");
});
