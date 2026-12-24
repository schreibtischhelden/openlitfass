// Not a test: gives i18n.js the English texts of a built page, like
// german-page.test.js. Import it before the module under test.
import fs from "node:fs";
import path from "node:path";

const texts = fs.readFileSync(path.join(import.meta.dirname, "..", "locales", "en.json"), "utf8");
globalThis.document = /** @type {any} */ ({
  getElementById: (id) => (id === "texts" ? { dataset: { locale: "en" }, textContent: texts } : null)
});
