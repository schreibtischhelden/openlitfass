// Run with `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import { siteUnderRoot, underRoot } from "./site-path.js";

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
    feeds: { all: "kalender/alle.ics", events: "kalender/termin/", categories: { Musik: "kalender/kategorie/musik.ics" } },
  };

  // Act
  const seen = siteUnderRoot(site, "../");

  // Assert
  assert.equal(seen.privacyUrl, "../datenschutz.html");
  assert.equal(seen.submitUrl, "mailto:a@musterstadt.test");
  assert.deepEqual(seen.feeds, {
    all: "../kalender/alle.ics", events: "../kalender/termin/", places: undefined,
    categories: { Musik: "../kalender/kategorie/musik.ics" },
  });
});

test("at the root the configuration stays as it is", () => {
  const site = { imprintUrl: "impressum.html" };

  assert.equal(siteUnderRoot(site, ""), site);
});
