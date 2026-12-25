// Unit tests for message.js. Run with `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import { html } from "../lib/html.js";
import { messageHtml } from "./message.js";

test("a message has its title, its hint and one action", () => {
  const markup = String(messageHtml({ title: "Nothing here", hint: "Look elsewhere", action: { label: "Show", href: "#orte" } }));

  assert.equal(markup, '<p class="empty-state__title">Nothing here</p><p class="empty-state__hint">Look elsewhere</p><a class="btn" href="#orte">Show</a>');
});

test("the title of a page is its heading", () => {
  assert.match(String(messageHtml({ title: "Gone" }, { isPage: true })), /^<h1 class="empty-state__title">Gone<\/h1>$/);
});

test("an action without an address is a button", () => {
  assert.match(String(messageHtml({ title: "", action: { label: "Clear", id: "emptySearch" } })), /<button type="button" class="btn" id="emptySearch">Clear<\/button>$/);
  assert.match(String(messageHtml({ title: "", action: { label: "Again", isReload: true } })), /<button type="button" class="btn" data-reload>Again<\/button>$/);
});

test("the text of a title is escaped, its markup is not", () => {
  assert.match(String(messageHtml({ title: "<b>x</b>" })), /&lt;b&gt;/);
  assert.match(String(messageHtml({ title: html`<span lang="de">x</span>` })), /<span lang="de">/);
});
