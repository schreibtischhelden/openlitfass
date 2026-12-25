// Unit tests for state.js, the parts without a page. Run with
// `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import { pageTitle, state } from "./state.js";

test("pageTitle names the view, then the site", (t) => {
  // Arrange
  const { site } = state;
  t.after(() => { state.site = site; });
  state.site = { name: "Musterstadt-Termine" };

  // Act
  const title = pageTitle("Orte");

  // Assert
  assert.equal(title, "Orte – Musterstadt-Termine");
});
