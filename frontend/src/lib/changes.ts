// Turns the file changes a coding reply made into what the chat shows.
import type { Action, Change } from "./types";

/** Everything one reply did to a single file, in order. `size` is set when
 *  the file is shown by its size rather than line by line. */
export interface FileChanges { path: string; kind: Change["kind"]; added: number; removed: number; size?: number; changes: Change[] }

/** Groups a reply's saved file changes by file, keeping first-seen order. */
export function groupChanges(actions?: Action[]): FileChanges[] {
  const files = new Map<string, FileChanges>();
  for (const c of (actions ?? []).flatMap((a) => a.change ? [a.change] : a.changes ?? [])) {
    // A file moved after earlier changes in this reply is listed once, at
    // its new place. A new file stays new wherever it goes.
    const was = c.kind === "move" && c.from ? files.get(c.from) : undefined;
    if (was && c.from) {
      files.delete(c.from);
      files.set(c.path, { ...was, path: c.path, kind: was.kind === "create" ? "create" : "move", changes: [...was.changes, c] });
      continue;
    }
    const f = files.get(c.path);
    if (!f) {
      files.set(c.path, { path: c.path, kind: c.kind, added: c.added, removed: c.removed, size: c.size, changes: [c] });
      continue;
    }
    f.size = c.size;
    f.added += c.added;
    f.removed += c.removed;
    f.changes.push(c);
    // A file made in this reply stays new through later edits. Removing it
    // wins; bringing a removed file back counts as editing it.
    if (c.kind === "delete") f.kind = "delete";
    else if (f.kind === "delete") f.kind = "edit";
  }
  // Every line of a file made in this reply is new, so later edits to it
  // count once: what it holds now.
  for (const f of files.values()) {
    if (f.kind === "create") { f.added = Math.max(0, f.added - f.removed); f.removed = 0; }
  }
  return [...files.values()];
}

export const plural = (n: number, word: string) => `${n} ${word}${n === 1 ? "" : "s"}`;

/** "Edited 3 files, created 1 file" */
export function summarizeChanges(files: { kind: Change["kind"] }[]) {
  const count = (k: Change["kind"]) => files.filter((f) => f.kind === k).length;
  const parts = ([["edit", "edited"], ["create", "created"], ["move", "moved"], ["delete", "removed"]] as const)
    .filter(([k]) => count(k) > 0)
    .map(([k, verb]) => `${verb} ${plural(count(k), "file")}`);
  const text = parts.join(", ");
  return text.charAt(0).toUpperCase() + text.slice(1);
}

export type DiffRow = { gap: true } | { gap?: false; kind: "add" | "del" | "ctx"; old?: number; now?: number; text: string };

/** Reads unified-diff hunks into numbered rows, with a gap row wherever
 *  unchanged lines were skipped. */
export function diffRows(diff: string): DiffRow[] {
  const rows: DiffRow[] = [];
  let a = 0, b = 0;
  for (const line of diff.split("\n")) {
    const hunk = /^@@ -(\d+),\d+ \+(\d+),\d+ @@/.exec(line);
    if (hunk) {
      a = +hunk[1];
      b = +hunk[2];
      if (rows.length || a > 1 || b > 1) rows.push({ gap: true });
    } else if (line.startsWith("+")) rows.push({ kind: "add", now: b++, text: line.slice(1) });
    else if (line.startsWith("-")) rows.push({ kind: "del", old: a++, text: line.slice(1) });
    else if (line.startsWith(" ")) rows.push({ kind: "ctx", old: a++, now: b++, text: line.slice(1) });
  }
  return rows;
}
