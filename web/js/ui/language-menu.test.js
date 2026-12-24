// Unit tests for language-menu.js. Run with `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import { languageVersions, versionAddress } from "./language-menu.js";

test("another version keeps query and hash", () => {
  // Arrange
  const here = { href: "https://example.org/?utm_source=flyer#orte", search: "?utm_source=flyer", hash: "#orte" };

  // Act
  const address = versionAddress("en/", here);

  // Assert
  assert.equal(address, "https://example.org/en/?utm_source=flyer#orte");
});

test("a relative address starts at this page", () => {
  const here = { href: "https://example.org/en/events/a.html", search: "", hash: "" };

  assert.equal(versionAddress("../../termine/a.html", here), "https://example.org/termine/a.html");
});

test("a page without the menu offers no languages", () => {
  assert.deepEqual(languageVersions(), []);
});
