// The code editor's file list: a tree built from the flat list Go sends,
// and the search that narrows it.
import type { TreeItem } from "./types";

export interface TreeNode { name: string; path: string; dir: boolean; children: TreeNode[] }

const order = (a: TreeNode, b: TreeNode) =>
  a.dir !== b.dir ? (a.dir ? -1 : 1) : a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: "base" });

/** Builds the tree, folders first and then files, each in name order. The
 *  list comes from a walk, so a folder always comes before what's in it. */
export function buildTree(items: TreeItem[]): TreeNode[] {
  const root: TreeNode = { name: "", path: "", dir: true, children: [] };
  const dirs = new Map<string, TreeNode>([["", root]]);
  for (const it of items) {
    const slash = it.path.lastIndexOf("/");
    const parent = dirs.get(slash < 0 ? "" : it.path.slice(0, slash));
    if (!parent) continue;
    const node: TreeNode = { name: it.path.slice(slash + 1), path: it.path, dir: !!it.dir, children: [] };
    parent.children.push(node);
    if (node.dir) dirs.set(node.path, node);
  }
  const sort = (n: TreeNode) => { n.children.sort(order); n.children.forEach(sort); };
  sort(root);
  return root.children;
}

export interface Filtered {
  nodes: TreeNode[];
  /** Folders opened to show what matched. */
  open: Set<string>;
  /** How many files and folders matched, up to the cap. */
  count: number;
  /** More matched than are shown. */
  more: boolean;
}

/** Narrows the tree to what matches the search, with the folders around
 *  each match. A search with a / in it looks at whole paths, otherwise at
 *  names. A folder that matches is shown closed, with all it holds. */
export function filterTree(nodes: TreeNode[], query: string, cap = 400): Filtered {
  const q = query.trim().toLowerCase();
  const byPath = q.includes("/");
  const open = new Set<string>();
  let count = 0;
  let more = false;
  const walk = (list: TreeNode[]): TreeNode[] => {
    const out: TreeNode[] = [];
    for (const n of list) {
      if ((byPath ? n.path : n.name).toLowerCase().includes(q)) {
        if (count >= cap) { more = true; continue; }
        count++;
        out.push(n);
        continue;
      }
      if (!n.dir) continue;
      const kids = walk(n.children);
      if (kids.length) {
        open.add(n.path);
        out.push({ ...n, children: kids });
      }
    }
    return out;
  };
  return { nodes: q ? walk(nodes) : nodes, open, count, more };
}

/** Splits a name around the first place the search matches it, to mark it. */
export function markMatch(name: string, query: string): [string, string, string] {
  const q = query.trim().toLowerCase().split("/").pop() ?? "";
  const i = q ? name.toLowerCase().indexOf(q) : -1;
  return i < 0 ? [name, "", ""] : [name.slice(0, i), name.slice(i, i + q.length), name.slice(i + q.length)];
}

/** The folders a path lies in, outermost first. */
export function parentsOf(path: string): string[] {
  const parts = path.split("/");
  return parts.slice(0, -1).map((_, i) => parts.slice(0, i + 1).join("/"));
}
