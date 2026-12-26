// Unit tests for language-menu.js. Run with `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import { languageVersions, versionAddress } from "./language-menu.js";

test("another version keeps query and hash", () => {
  // Arrange
  const here = { href: "https://musterstadt.test/de/orte/?utm_source=flyer#hof", search: "?utm_source=flyer", hash: "#hof" };

  // Act
  const address = versionAddress("../../en/places/", here);

  // Assert
  assert.equal(address, "https://musterstadt.test/en/places/?utm_source=flyer#hof");
});

test("a relative address starts at this page", () => {
  const here = { href: "https://musterstadt.test/en/events/a.html", search: "", hash: "" };

  assert.equal(versionAddress("../../de/termine/a.html", here), "https://musterstadt.test/de/termine/a.html");
});

test("a page without the menu offers no languages", () => {
  assert.deepEqual(languageVersions(), []);
});
