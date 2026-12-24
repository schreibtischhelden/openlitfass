// Not a test: gives i18n.js the German texts of a built page. Import it before
// the module under test. The name keeps it out of the site like the tests.
import fs from "node:fs";
import path from "node:path";

const texts = fs.readFileSync(path.join(import.meta.dirname, "..", "locales", "de.json"), "utf8");
globalThis.document = /** @type {any} */ ({
  getElementById: (id) => (id === "texts" ? { dataset: { locale: "de" }, textContent: texts } : null)
});
