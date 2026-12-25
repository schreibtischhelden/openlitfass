// Unit tests for the language marks of ui/markup.js. Run with `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import "../german-page.test.js";
import { html } from "../lib/html.js";
import { contentLang, extLink, filterChip, inContent, textLink } from "./markup.js";

// Sets what build-site writes on the <html> element of a page.
function onPage(lang, contentTag, run) {
  const before = globalThis.document;
  globalThis.document = { ...before, documentElement: { lang, dataset: contentTag ? { contentLang: contentTag } : {} } };
  try {
    run();
  } finally {
    globalThis.document = before;
  }
}

test("a page in the language of the content has no language marks", () => {
  onPage("de", "", () => {
    assert.equal(String(contentLang()), "");
    assert.equal(inContent("Hof"), "Hof");
    assert.doesNotMatch(String(extLink("https://musterstadt.test", "x")), / lang=/);
  });
});

test("a page in another language marks the content, and its own texts inside it", () => {
  onPage("en", "de", () => {
    assert.equal(String(html`<p${contentLang()}>x</p>`), `<p lang="de">x</p>`);
    assert.equal(String(inContent("<Hof>")), `<span lang="de">&lt;Hof&gt;</span>`);
    assert.equal(inContent(""), "");
    assert.match(String(extLink("https://musterstadt.test", "x")), /<span class="sr-only" lang="en">/);
  });
});

test("content that names its language is marked with it, unless the page has the same", () => {
  onPage("de", "", () => {
    assert.equal(String(contentLang("en-GB")), ' lang="en-GB"');
    assert.equal(String(contentLang("de-AT")), "");
    assert.match(String(textLink("en")("https://musterstadt.test")), /<span class="sr-only" lang="de">/);
    assert.doesNotMatch(String(textLink()("https://musterstadt.test")), / lang=/);
  });
  onPage("en", "de", () => {
    assert.equal(String(contentLang("en-GB")), "");
    assert.equal(String(contentLang("")), "");
  });
});

test("only the chips of categories carry the language of the content", () => {
  onPage("en", "de", () => {
    assert.match(String(filterChip("category", "Musik", "Musik", [])), /<span lang="de">Musik<\/span>/);
    assert.match(String(filterChip("near", "1", "1 km", [])), /<span>1 km<\/span>/);
  });
});
