/* openLitfass – paging through periods and events
   By swiping, with the arrow keys, and with the buttons of the detail view. */
import { eventAddress, replaceAddress } from "./address.js";
import { canStepRange, stepRange } from "./filters.js";
import { route } from "./router.js";
import { el, state } from "./state.js";
import { Swipe, bindZoomState, inHorizontalScroller, isSliding, slide, snapBack } from "./ui/swipe.js";
import { neighbours } from "./views/detail.js";

/** @param {1 | -1} dir */
function neighbour(dir) {
  const ev = state.byId.get(state.detailId);
  if (!ev) return null;
  const { previous, next } = neighbours(ev);
  return dir > 0 ? next : previous;
}

// Replaces the address, so that "back" still leads to the list.
/** @param {1 | -1} dir */
function showNeighbour(dir) {
  if (isSliding()) return;
  const target = neighbour(dir);
  if (!target) { snapBack(el.viewDetail); return; }
  slide(el.viewDetail, dir, () => {
    replaceAddress(eventAddress(target.id));
    route();
  });
}

/** @param {1 | -1} dir */
function slideRange(dir) {
  if (isSliding() || !canStepRange(dir)) { snapBack(el.viewList); return; }
  slide(el.viewList, dir, () => stepRange(dir));
}

/** @param {KeyboardEvent} e */
function onKey(e) {
  if (e.key !== "ArrowLeft" && e.key !== "ArrowRight") return;
  if (e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return;
  if (document.querySelector("dialog[open]")) return; // not behind a dialog
  if (e.target instanceof Element &&
      (e.target.closest("input, textarea, select, [contenteditable]") || inHorizontalScroller(e.target, document.body))) return;
  const dir = e.key === "ArrowRight" ? 1 : -1;
  if (state.view === "detail") {
    e.preventDefault();
    showNeighbour(dir);
  } else if (state.view === "list" && canStepRange(dir)) {
    e.preventDefault();
    slideRange(dir);
  }
}

/** Binds touch, keys and buttons. */
export function bindPaging() {
  new Swipe(el.viewDetail, {
    active: () => state.view === "detail" && state.byId.has(state.detailId),
    canGo: (dir) => neighbour(dir) !== null,
    go: showNeighbour
  });
  new Swipe(el.viewList, { active: () => state.view === "list", canGo: canStepRange, go: slideRange });
  bindZoomState();
  document.addEventListener("keydown", onKey);
  el.viewDetail.addEventListener("click", (e) => {
    const target = /** @type {Element} */ (e.target);
    if (target.closest("#detailPrev")) showNeighbour(-1);
    if (target.closest("#detailNext")) showNeighbour(1);
  });
}
