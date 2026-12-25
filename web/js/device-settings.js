/* openLitfass – settings on the device (#69)
   No cookies: what somebody sets lives only in the localStorage of this
   browser, under the key openlitfass:settings. It is written only when
   somebody changes something (or old data has to move).

   Version: "v" is the openLitfass version in which the schema last changed,
   "rev" counts changes within that version (from 0). When the schema changes,
   MIGRATIONS gets a new step and SCHEMA its version. Rules:
   - unknown fields are kept (a newer version may know them)
   - broken JSON: defaults; the key is overwritten only on the next save
   - stored state newer than this code (downgrade): read what is known, write
     nothing back
   See docs: decision record "Settings on the device".
   Used by main.js, map.js, image.js and the static pages. */

const KEY = "openlitfass:settings";
const PREFIX = "openlitfass:";
const SCHEMA = { v: "0.6.0", rev: 0 };

/** @typedef {"theme" | "maps" | "images" | "language"} Setting */
/** @typedef {Record<string, unknown> & { v?: string, rev?: number }} Stored What the key holds, unknown fields included. */
/** @typedef {ReturnType<typeof safeStore>} Store */

/** @type {Record<Setting, { values: string[], fallback: string }>} */
const FIELDS = {
  theme: { values: ["system", "light", "dark"], fallback: "system" },
  maps: { values: ["click", "auto", "off"], fallback: "click" },
  images: { values: ["click", "auto", "off"], fallback: "click" },
  // The interface language the visitor chose; "" follows the browser
  // (language.js reads it before any module).
  language: { values: ["", "de", "en"], fallback: "" }
};

// Steps in ascending order. migrate(s, store) changes s and may read and
// remove old keys through store.
const MIGRATIONS = [
  {
    v: "0.6.0", rev: 0,
    // Up to 0.5: only the colour scheme under openlitfass:theme
    // ("light"/"dark", missing = system).
    migrate(/** @type {Stored} */ s, /** @type {Store} */ store) {
      const old = store.get(`${PREFIX}theme`);
      if (old === "light" || old === "dark") s.theme = old;
      store.remove(`${PREFIX}theme`);
    }
  }
];

/** @param {unknown} v */
function semver(v) {
  const m = /^(\d+)\.(\d+)\.(\d+)/.exec(String(v || ""));
  return m ? [Number(m[1]), Number(m[2]), Number(m[3])] : [0, 0, 0];
}

/**
 * Compares two schema states, first by version, then by rev.
 *
 * @param {{ v?: string, rev?: number }} a
 * @param {{ v?: string, rev?: number }} b
 * @returns {number} <0, 0 or >0, as for sort.
 */
export function compareSchema(a, b) {
  const x = semver(a.v);
  const y = semver(b.v);
  for (let i = 0; i < 3; i++) if (x[i] !== y[i]) return x[i] - y[i];
  return (Number(a.rev) || 0) - (Number(b.rev) || 0);
}

/**
 * @param {string} name
 * @param {unknown} value
 */
function isValid(name, value) {
  return Object.hasOwn(FIELDS, name) &&
    FIELDS[/** @type {Setting} */ (name)].values.includes(/** @type {string} */ (value));
}

// Access to localStorage that never throws: it may be blocked or full.
/** @param {() => Storage} storage */
function safeStore(storage) {
  return {
    get(/** @type {string} */ k) { try { return storage().getItem(k); } catch { return null; } },
    set(/** @type {string} */ k, /** @type {string} */ v) { try { storage().setItem(k, v); return true; } catch { return false; } },
    remove(/** @type {string} */ k) { try { storage().removeItem(k); } catch { /* blocked */ } }
  };
}

/**
 * @param {string | null} raw
 * @returns {Stored | null}
 */
function parseStored(raw) {
  try {
    const parsed = JSON.parse(raw || "null");
    return parsed && typeof parsed === "object" && !Array.isArray(parsed) ? parsed : null;
  } catch {
    return null; // broken: defaults
  }
}

/** The settings of this device: stored values, migration and the theme. */
export class DeviceSettings {
  #env;
  #store;
  #data = /** @type {Stored} */ ({}); // the stored object (including unknown fields)
  #readOnly = false;
  #unsaved = false; // a write failed: memory is ahead of the storage

  /**
   * @param {object} env What the settings touch; tests pass fakes.
   * @param {() => Storage} env.storage May throw when storage is blocked.
   * @param {Element} [env.root] Element that carries data-theme.
   * @param {CacheStorage} [env.caches]
   * @param {ServiceWorkerContainer} [env.serviceWorker]
   */
  constructor(env) {
    this.#env = env;
    this.#store = safeStore(env.storage);
    this.#load();
    this.#applyTheme();
  }

  #load() {
    const stored = parseStored(this.#store.get(KEY));
    this.#data = stored || {};
    const from = stored ? { v: stored.v, rev: stored.rev } : { v: "0.0.0", rev: 0 };
    if (compareSchema(from, SCHEMA) > 0) {
      this.#readOnly = true;
      return;
    }
    const hadLegacy = !stored && this.#store.get(`${PREFIX}theme`) !== null;
    for (const step of MIGRATIONS) {
      if (compareSchema(step, from) > 0) step.migrate(this.#data, this.#store);
    }
    // Without a stored state, write only when old data moved: otherwise the
    // storage stays empty until somebody sets something.
    if ((stored || hadLegacy) && compareSchema(from, SCHEMA) < 0) this.#save();
  }

  #save() {
    Object.assign(this.#data, SCHEMA);
    this.#unsaved = !this.#store.set(KEY, JSON.stringify(this.#data));
  }

  // Another tab may have written since: a change is applied to what is stored
  // now. What could not be written or read stays.
  #reload() {
    if (this.#unsaved) return;
    try { this.#env.storage().getItem(KEY); } catch { return; }
    this.#readOnly = false;
    this.#load();
  }

  #applyTheme() {
    const theme = this.get("theme");
    if (theme === "system") this.#env.root?.removeAttribute("data-theme");
    else this.#env.root?.setAttribute("data-theme", theme);
  }

  #reset() {
    this.#data = {};
    this.#readOnly = false;
    this.#unsaved = false;
    this.#applyTheme();
  }

  /** True when a newer version of the site wrote the settings. */
  get readOnly() { return this.#readOnly; }

  /**
   * @param {Setting} name
   * @param {string} [fallback] A default that depends on the site.
   * @returns {string} The stored value, or the default.
   */
  get(name, fallback = FIELDS[name].fallback) {
    const v = this.#data[name];
    return isValid(name, v) ? /** @type {string} */ (v) : fallback;
  }

  /**
   * Stores a value; unknown names and values are ignored.
   *
   * @param {string} name
   * @param {string} value
   */
  set(name, value) {
    if (!isValid(name, value)) return;
    this.#reload();
    if (this.#readOnly) return;
    this.#data[name] = value;
    this.#save();
    this.#applyTheme();
  }

  /**
   * Everything this site keeps in localStorage, sorted by key.
   *
   * @returns {{ key: string, value: string }[]}
   */
  entries() {
    const out = [];
    try {
      const storage = this.#env.storage();
      for (let i = 0; i < storage.length; i++) {
        const key = storage.key(i);
        if (key?.startsWith(PREFIX)) out.push({ key, value: storage.getItem(key) || "" });
      }
    } catch { /* blocked: nothing stored */ }
    return out.sort((a, b) => (a.key < b.key ? -1 : 1));
  }

  /**
   * Removes one entry of this site.
   *
   * @param {string} key
   */
  remove(key) {
    if (String(key).startsWith(PREFIX)) this.#store.remove(key);
    if (key === KEY) this.#reset();
  }

  /**
   * Deletes everything openLitfass put on the device: localStorage, the
   * offline copy (Cache Storage) and the service worker.
   *
   * @returns {Promise<void>}
   */
  async clearAll() {
    for (const { key } of this.entries()) this.#store.remove(key);
    this.#reset();
    await Promise.allSettled([this.#deleteCaches(), this.#unregisterWorker()]);
  }

  async #deleteCaches() {
    const { caches } = this.#env;
    const keys = await caches?.keys() ?? [];
    await Promise.all(keys.filter((k) => k.startsWith("openlitfass-") || k.startsWith("openlitfass:")).map((k) => /** @type {CacheStorage} */ (caches).delete(k)));
  }

  async #unregisterWorker() {
    const registrations = await this.#env.serviceWorker?.getRegistrations?.() ?? [];
    await Promise.all(registrations.map((r) => r.unregister()));
  }
}

/** The settings of this page. */
export const settings = new DeviceSettings({
  storage: () => window.localStorage,
  root: globalThis.document?.documentElement,
  caches: globalThis.caches,
  serviceWorker: globalThis.navigator?.serviceWorker
});
