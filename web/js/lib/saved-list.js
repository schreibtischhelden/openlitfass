/* openLitfass – events a visitor has saved, only in this browser */

const PREFIX = "openlitfass:saved:";

/**
 * Storage keys of a site. A site is the directory the app is served from, so
 * that instances sharing a host keep their own lists, while the addresses of
 * one app ("/kiez/" and "/kiez/index.html") share one.
 *
 * @param {URL} root Directory of the site, ending in "/".
 * @returns {{ key: string, formerKeys: string[] }} formerKeys: where up to
 *   0.15 kept a second list, as the key followed the address of the page.
 */
export function savedKeys(root) {
  const key = PREFIX + root.pathname;
  return { key, formerKeys: [`${key}index.html`] };
}

/**
 * Asks the browser not to evict what the site stores: Safari, for one, deletes
 * it after seven days without a visit. A browser may ask the visitor.
 *
 * @param {StorageManager} [manager] Missing in older browsers and on plain http.
 */
export function requestPersistence(manager = globalThis.navigator?.storage) {
  // A refusal needs no message: the list works as before, the browser may
  // only remove it some day.
  manager?.persist?.().catch(() => {});
}

/**
 * Ids of the saved events, kept in localStorage. Without storage (private
 * window, blocked) the list lasts until the page closes.
 */
export class SavedList {
  #ids;
  #storage;
  #unsaved = false; // a write failed: memory is ahead of the storage

  /**
   * @param {string} key Entry in the storage.
   * @param {() => Storage} [storage] Throws when access is blocked.
   * @param {string[]} [formerKeys] Entries whose ids move to key.
   */
  constructor(key, storage = () => localStorage, formerKeys = []) {
    this.key = key;
    this.#storage = storage;
    this.#ids = new Set(this.#read(key));
    for (const former of formerKeys) this.#adopt(former);
  }

  /**
   * @param {string} key
   * @returns {string[] | null} null without a readable list.
   */
  #read(key) {
    try {
      const ids = JSON.parse(this.#storage().getItem(key) ?? "null");
      return Array.isArray(ids) ? ids : null;
    } catch {
      return null;
    }
  }

  /** @returns {boolean} False when the list lasts only until the page closes. */
  #write() {
    try {
      this.#storage().setItem(this.key, JSON.stringify([...this.#ids]));
      this.#unsaved = false;
      return true;
    } catch {
      this.#unsaved = true;
      return false;
    }
  }

  // The former entry is removed, or a deleted or unstarred event would come
  // back with the next load. It stays when its ids could not be written.
  /** @param {string} former */
  #adopt(former) {
    const ids = this.#read(former);
    if (!ids) return;
    for (const id of ids) this.#ids.add(id);
    if (ids.length && !this.#write()) return;
    try { this.#storage().removeItem(former); } catch { /* merged again next time */ }
  }

  /**
   * Takes over what another tab or the installed app has stored since. The list
   * in memory stays when the storage is blocked, when its entry is broken, and
   * when it holds changes that could not be written.
   */
  reload() {
    if (this.#unsaved) return;
    try {
      const raw = this.#storage().getItem(this.key);
      const ids = raw === null ? [] : JSON.parse(raw);
      if (Array.isArray(ids)) this.#ids = new Set(ids);
    } catch { /* blocked or broken: keep */ }
  }

  /** @param {string} id */
  has(id) { return this.#ids.has(id); }

  /**
   * Saves or forgets an event: the opposite of what has() said, even when
   * another tab has changed the stored list in between.
   *
   * @param {string} id
   * @returns {boolean} True when this saved the first event of the list.
   */
  toggle(id) {
    const save = !this.#ids.has(id);
    this.reload();
    const first = save && this.#ids.size === 0;
    if (save) this.#ids.add(id);
    else this.#ids.delete(id);
    this.#write();
    return first;
  }

  /**
   * Follows events that got a new id.
   *
   * @param {Map<string, string>} aliasOf Former id to id.
   */
  rename(aliasOf) {
    this.reload();
    const former = [...this.#ids].filter((id) => aliasOf.has(id));
    if (!former.length) return;
    for (const id of former) {
      this.#ids.delete(id);
      this.#ids.add(/** @type {string} */ (aliasOf.get(id)));
    }
    this.#write();
  }

  /** Forgets the list; the caller has removed the stored entry. */
  clear() {
    this.#ids.clear();
    this.#unsaved = false;
  }

  /**
   * @param {(id: string) => boolean} isKnown
   * @returns {number} How many of the known events are saved.
   */
  count(isKnown) { return [...this.#ids].filter(isKnown).length; }
}
