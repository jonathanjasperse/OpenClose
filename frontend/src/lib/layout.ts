// How the window is divided when chats, terminals and the browser sit side by
// side. It is a tree: a leaf shows one place, holding a chat or a few tools
// behind tabs, and a split puts two trees beside or above each other.

/** A chat's place is called "chat:1" and so on, whichever chat it shows. The
 *  tools are "browser", "ai" (the AI's terminal) and "term:1" and so on. */
export type Item = string;
export interface Leaf { items: Item[]; active: Item }
export interface Split { dir: "row" | "column"; at: number; a: Tree; b: Tree }
export type Tree = Leaf | Split;
export type Side = "left" | "right" | "top" | "bottom" | "middle";
export interface Box { x: number; y: number; w: number; h: number }
export interface Tile { items: Item[]; active: Item; box: Box }
/** The line between two parts, which can be dragged. */
export interface Grip { path: string; dir: Split["dir"]; box: Box; from: number; size: number }

export const isChat = (item: Item) => item.startsWith("chat:");
const isLeaf = (t: Tree): t is Leaf => "items" in t;
export const leaf = (...items: Item[]): Leaf => ({ items, active: items[0] });

export function leaves(t: Tree): Leaf[] {
  return isLeaf(t) ? [t] : [...leaves(t.a), ...leaves(t.b)];
}
export const itemsOf = (t: Tree): Item[] => leaves(t).flatMap((l) => l.items);
export const leafOf = (t: Tree, item: Item) => leaves(t).find((l) => l.items.includes(item));

/** Rebuilds the leaf that holds an item. */
function change(t: Tree, item: Item, to: (l: Leaf) => Tree): Tree {
  if (isLeaf(t)) return t.items.includes(item) ? to(t) : t;
  const a = change(t.a, item, to), b = change(t.b, item, to);
  return a === t.a && b === t.b ? t : { ...t, a, b };
}

export const show = (t: Tree, item: Item) => change(t, item, (l) => (l.active === item ? l : { ...l, active: item }));

/** Takes an item out. What was beside it takes its room. */
export function remove(t: Tree, item: Item): Tree | null {
  if (isLeaf(t)) {
    const i = t.items.indexOf(item);
    if (i < 0) return t;
    const items = t.items.filter((x) => x !== item);
    if (!items.length) return null;
    return { items, active: t.active === item ? items[Math.min(i, items.length - 1)] : t.active };
  }
  const a = remove(t.a, item), b = remove(t.b, item);
  if (!a) return b;
  if (!b) return a;
  return a === t.a && b === t.b ? t : { ...t, a, b };
}

/** Puts a new item beside the place that holds `next`, or behind a tab in it. */
export function add(t: Tree, item: Item, next: Item, side: Side, share = 0.5): Tree {
  return change(t, next, (l) => {
    if (side === "middle") return { items: [...l.items, item], active: item };
    const first = side === "left" || side === "top";
    return {
      dir: side === "left" || side === "right" ? "row" : "column",
      at: first ? share : 1 - share, a: first ? leaf(item) : l, b: first ? l : leaf(item),
    };
  });
}

/** Moves an item that is on screen to a side of another place. */
export function move(t: Tree, item: Item, next: Item, side: Side): Tree {
  const from = leafOf(t, item), to = leafOf(t, next);
  if (!from || !to) return t;
  if (from === to) {
    if (from.items.length === 1 || side === "middle") return show(t, item);
    next = to.items.find((x) => x !== item)!;
  }
  return add(remove(t, item)!, item, next, side);
}

/** Puts a tool with the others, or in a panel on the right if there are none. */
export function addTool(t: Tree, item: Item, panel: number): Tree {
  const all = leaves(t).filter((l) => !isChat(l.active));
  if (all.length) return add(t, item, all[all.length - 1].items[0], "middle");
  return { dir: "row", at: 1 - panel, a: t, b: leaf(item) };
}

/** Changes how much room the first part of a split has. A path is the way to
 *  the split from the top, a letter for each step. */
export function resize(t: Tree, path: string, at: number): Tree {
  if (isLeaf(t)) return t;
  if (!path) return { ...t, at: Math.min(0.95, Math.max(0.05, at)) };
  const side = path[0] as "a" | "b";
  return { ...t, [side]: resize(t[side], path.slice(1), at) };
}

// The least room a chat and a tool can be used in.
const least = { chat: { w: 360, h: 330 }, tool: { w: 280, h: 150 } };
type Keep = (item: Item) => boolean;

/** The least room what is shown of a tree needs, or null when nothing is. */
export function needs(t: Tree, keep: Keep): { w: number; h: number } | null {
  if (isLeaf(t)) {
    const item = t.items.find(keep);
    return item ? (isChat(item) ? least.chat : least.tool) : null;
  }
  const a = needs(t.a, keep), b = needs(t.b, keep);
  if (!a || !b) return a ?? b;
  return t.dir === "row" ? { w: a.w + b.w, h: Math.max(a.h, b.h) } : { w: Math.max(a.w, b.w), h: a.h + b.h };
}

/** Works out where everything goes. Items that `keep` leaves out are hidden,
 *  and what is beside them takes their room until they are back. */
export function place(t: Tree, box: Box, keep: Keep): { tiles: Tile[]; grips: Grip[] } {
  const tiles: Tile[] = [], grips: Grip[] = [];
  const go = (t: Tree, box: Box, path: string) => {
    if (isLeaf(t)) {
      const items = t.items.filter(keep);
      if (items.length) tiles.push({ items, active: items.includes(t.active) ? t.active : items[0], box });
      return;
    }
    const a = needs(t.a, keep), b = needs(t.b, keep);
    if (!a || !b) {
      if (a) go(t.a, box, path + "a");
      if (b) go(t.b, box, path + "b");
      return;
    }
    const row = t.dir === "row";
    const size = row ? box.w : box.h, la = row ? a.w : a.h, lb = row ? b.w : b.h;
    // With too little room for both, each gets its part of it.
    const cut = Math.round(la + lb > size ? (size * la) / (la + lb) : Math.min(size - lb, Math.max(la, size * t.at)));
    go(t.a, row ? { ...box, w: cut } : { ...box, h: cut }, path + "a");
    go(t.b, row ? { ...box, x: box.x + cut, w: size - cut } : { ...box, y: box.y + cut, h: size - cut }, path + "b");
    grips.push({
      path, dir: t.dir, from: row ? box.x : box.y, size,
      box: row ? { x: box.x + cut - 4, y: box.y, w: 8, h: box.h } : { x: box.x, y: box.y + cut - 4, w: box.w, h: 8 },
    });
  };
  go(t, box, "");
  return { tiles, grips };
}

/** The sides of a place, the one nearest to the mouse first. The middle counts
 *  only when what is dragged could go there. */
export function sidesAt(box: Box, x: number, y: number, middle: boolean): Side[] {
  const fx = (x - box.x) / box.w, fy = (y - box.y) / box.h;
  if (middle && fx > 0.28 && fx < 0.72 && fy > 0.28 && fy < 0.72) return ["middle"];
  const near: [Side, number][] = [["left", fx], ["right", 1 - fx], ["top", fy], ["bottom", 1 - fy]];
  return near.sort((a, b) => a[1] - b[1]).map(([side]) => side);
}
