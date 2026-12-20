// Splits a reply's text around the screenshots sent while the AI was writing.
import type { Action } from "./types";

/** One piece of a reply in display order: text, or the screenshots sent next. */
export type ReplyPart = { text: string } | { shots: Action[] };

/** Splits `text` at the places the AI sent screenshots. `at` is the number of
 *  characters (Unicode code points) before the screenshot, matching Go's rune
 *  count. Screenshots without `at` (older replies) stay at the start. */
export function replyParts(text: string, actions?: Action[]): ReplyPart[] {
  const shots = (actions ?? []).filter((a) => a.shot);
  if (!shots.length) return text ? [{ text }] : [];
  const chars = Array.from(text);
  const byAt = new Map<number, Action[]>();
  for (const a of shots) {
    const at = Math.max(0, Math.min(chars.length, a.at ?? 0));
    const group = byAt.get(at);
    if (group) group.push(a);
    else byAt.set(at, [a]);
  }
  const parts: ReplyPart[] = [];
  let from = 0;
  for (const at of [...byAt.keys()].sort((a, b) => a - b)) {
    if (at > from) parts.push({ text: chars.slice(from, at).join("") });
    parts.push({ shots: byAt.get(at)! });
    from = at;
  }
  if (from < chars.length) parts.push({ text: chars.slice(from).join("") });
  return parts;
}
