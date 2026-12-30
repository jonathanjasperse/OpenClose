// Dragging chats, terminals and the browser. It follows the pointer itself
// instead of using the browser's own drag and drop, which can't tell where
// something is let go outside the window, and gets lost over a web page.
import { useSyncExternalStore, type PointerEvent as Press } from "react";

export interface DragItem {
  /** A chat from the list, or a place on screen that holds a chat or a tool. */
  kind: "chat" | "place";
  id: string;
  label: string;
  /** It can have a window of its own. */
  alone: boolean;
}
export interface Drag { item: DragItem; x: number; y: number; screenX: number; screenY: number }

let drag: Drag | null = null;
let folder: string | null = null; // the chat folder under the mouse
let drop: ((d: Drag) => void) | null = null;
const listeners = new Set<() => void>();
const tell = () => listeners.forEach((l) => l());
const listen = (l: () => void) => { listeners.add(l); return () => { listeners.delete(l); }; };

export const useDrag = () => useSyncExternalStore(listen, () => drag);
/** The folder a chat would go in if it were let go now, "" for none. */
export const useFolderUnder = () => useSyncExternalStore(listen, () => folder);
export function setFolderUnder(id: string | null) {
  if (id !== folder) { folder = id; tell(); }
}
/** Says what to do when something is let go. */
export function onDrop(to: (d: Drag) => void) {
  drop = to;
  return () => { if (drop === to) drop = null; };
}

/** Scrolls the list of chats while something is held near its top or bottom,
 *  so a folder that is out of sight can be reached. */
function scrollList() {
  const list = document.querySelector(".chat-list");
  if (!drag || !list) return;
  const { x, y } = drag, r = list.getBoundingClientRect();
  if (x < r.left || x > r.right) return;
  const by = y < r.top + 36 ? -8 : y > r.bottom - 36 ? 8 : 0, was = list.scrollTop;
  list.scrollTop += by;
  if (list.scrollTop !== was) { drag = { ...drag }; tell(); } // another row is under the mouse now
}

const FAR = 6; // pixels before a press counts as a drag rather than a click

/** Gives an element what makes it draggable. */
export const draggable = (item: DragItem) => ({ onPointerDown: (e: Press) => press(e, item) });

function press(e: Press, item: DragItem) {
  if (e.button !== 0 || (e.target as Element).closest("input, .x, .more, .pin-btn")) return;
  const { pointerId, clientX, clientY } = e;
  let scrolling = 0;
  const move = (e: PointerEvent) => {
    if (e.pointerId !== pointerId) return;
    if (!drag) {
      if (Math.hypot(e.clientX - clientX, e.clientY - clientY) < FAR) return;
      // Held by the page itself, so the pointer is followed over web pages
      // and outside the window, even if what was pressed goes away.
      document.body.setPointerCapture(pointerId);
      document.body.classList.add("moving");
      getSelection()?.removeAllRanges();
      scrolling = window.setInterval(scrollList, 16);
    }
    drag = { item, x: e.clientX, y: e.clientY, screenX: e.screenX, screenY: e.screenY };
    tell();
  };
  const end = (dropped: boolean) => {
    clearInterval(scrolling);
    window.removeEventListener("pointermove", move);
    window.removeEventListener("pointerup", up);
    window.removeEventListener("pointercancel", cancel);
    window.removeEventListener("keydown", key, true);
    const last = drag;
    if (!last) return;
    // Letting go also clicks, which would open what was dragged.
    const click = (e: Event) => { e.stopPropagation(); e.preventDefault(); };
    window.addEventListener("click", click, true);
    setTimeout(() => window.removeEventListener("click", click, true));
    document.body.classList.remove("moving");
    if (dropped) drop?.(last);
    drag = null;
    folder = null;
    tell();
  };
  const up = (e: PointerEvent) => { if (e.pointerId === pointerId) { if (drag) move(e); end(true); } };
  const cancel = (e: PointerEvent) => { if (e.pointerId === pointerId) end(false); };
  const key = (e: KeyboardEvent) => {
    if (e.key !== "Escape" || !drag) return;
    e.preventDefault();
    e.stopPropagation();
    if (document.body.hasPointerCapture(pointerId)) document.body.releasePointerCapture(pointerId);
    end(false);
  };
  window.addEventListener("pointermove", move);
  window.addEventListener("pointerup", up);
  window.addEventListener("pointercancel", cancel);
  window.addEventListener("keydown", key, true);
}

