/* openLitfass – events a visitor has saved, only in this browser */

/**
 * Ids of the saved events, kept in localStorage. Without storage (private
 * window, blocked) the list lasts until the page closes.
 */
export class SavedList {
  #ids;
  #storage;

  /**
   * @param {string} key Entry in the storage.
   * @param {() => Storage} [storage] Throws when access is blocked.
   */
  constructor(key, storage = () => localStorage) {
    this.key = key;
    this.#storage = storage;
    this.#ids = new Set(this.#read());
  }

  #read() {
    try {
      const ids = JSON.parse(this.#storage().getItem(this.key) || "[]");
      return Array.isArray(ids) ? ids : [];
    } catch {
      return [];
    }
  }

  #write() {
    try { this.#storage().setItem(this.key, JSON.stringify([...this.#ids])); } catch { /* only until the page closes */ }
  }

  /** @param {string} id */
  has(id) { return this.#ids.has(id); }

  /** @param {string} id */
  toggle(id) {
    if (!this.#ids.delete(id)) this.#ids.add(id);
    this.#write();
  }

  /**
   * Follows events that got a new id.
   *
   * @param {Map<string, string>} aliasOf Former id to id.
   */
  rename(aliasOf) {
    const former = [...this.#ids].filter((id) => aliasOf.has(id));
    if (!former.length) return;
    for (const id of former) {
      this.#ids.delete(id);
      this.#ids.add(aliasOf.get(id));
    }
    this.#write();
  }

  /** Forgets the list; the caller has removed the stored entry. */
  clear() { this.#ids.clear(); }

  /**
   * @param {(id: string) => boolean} isKnown
   * @returns {number} How many of the known events are saved.
   */
  count(isKnown) { return [...this.#ids].filter(isKnown).length; }
}
