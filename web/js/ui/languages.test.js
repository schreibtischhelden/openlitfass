// Unit tests for ui/languages.js. Run with `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import { sameView } from "./languages.js";

test("sameView keeps the filters and the view", () => {
  const url = sameView("https://example.events/en/", { search: "?kategorie=Sport", hash: "#ueber" });
  assert.equal(url, "https://example.events/en/?kategorie=Sport#ueber");
});

test("sameView adds nothing when there is nothing to keep", () => {
  assert.equal(sameView("https://example.events/en/", { search: "", hash: "" }), "https://example.events/en/");
});
