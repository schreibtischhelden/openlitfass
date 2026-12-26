// Run with `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import { siteInLanguage, siteUnderRoot, underRoot } from "./site-path.js";

test("a relative path is seen from the root, anything else stays", () => {
  assert.equal(underRoot("impressum.html", "../"), "../impressum.html");
  for (const path of ["https://musterstadt.test/a", "mailto:a@musterstadt.test", "/a", "#ueber", "", undefined]) {
    assert.equal(underRoot(path, "../"), path);
  }
});

test("every path of the site is below the root, others keep theirs", () => {
  // Arrange
  const site = {
    name: "Kiez", privacyUrl: "datenschutz.html", submitUrl: "mailto:a@musterstadt.test",
    feeds: { all: "feeds/all.ics", events: "feeds/event/", categories: { Musik: "feeds/category/musik.ics" } },
  };

  // Act
  const seen = siteUnderRoot(site, "../");

  // Assert
  assert.equal(seen.privacyUrl, "../datenschutz.html");
  assert.equal(seen.submitUrl, "mailto:a@musterstadt.test");
  assert.deepEqual(seen.feeds, {
    all: "../feeds/all.ics", events: "../feeds/event/", places: undefined,
    categories: { Musik: "../feeds/category/musik.ics" },
  });
});

test("at the root the configuration stays as it is", () => {
  const site = { imprintUrl: "impressum.html" };

  assert.equal(siteUnderRoot(site, ""), site);
});

test("a language with feeds of its own has them in its directory", () => {
  // Arrange
  const site = { imprintUrl: "impressum.html", feeds: { all: "feeds/all.ics", events: "feeds/event/" } };

  // Act
  const seen = siteUnderRoot(site, "../../", "en/");

  // Assert
  assert.equal(seen.imprintUrl, "../../impressum.html");
  assert.equal(seen.feeds?.all, "../../en/feeds/all.ics");
  assert.equal(seen.feeds?.events, "../../en/feeds/event/");
});

test("title and description follow the language, else stay as they are", () => {
  // Arrange
  const site = { title: "Kiez", description: "Events", translations: { de: { description: "Termine" } } };

  // Act
  const german = siteInLanguage(site, "de-AT");

  // Assert
  assert.equal(german.title, "Kiez");
  assert.equal(german.description, "Termine");
  assert.equal(siteInLanguage(site, "en"), site);
});
