// Find in the open chat (Ctrl+F). The matching is plain functions; the page
// side reads the text that is on screen, highlights it without touching the
// page (so React's view of it stays true) and scrolls a match into view.

/** The most matches found. Past this the count reads "1000+". */
export const MOST = 1000;

/** Lower-cases text without changing its length, so a position in the result
 *  is the same position in the original. Line breaks, tabs and no-break
 *  spaces count as plain spaces, the way they look on screen. */
export function fold(text: string): string {
  let out = "";
  for (const ch of text) {
    if (ch === "\n" || ch === "\r" || ch === "\t" || ch === " ") {
      out += " ";
      continue;
    }
    const low = ch.toLowerCase();
    out += low.length === ch.length ? low : ch;
  }
  return out;
}

/** Where `query` appears in `text`, ignoring case: [start, end) pairs, in order. */
export function positions(text: string, query: string, most = MOST): [number, number][] {
  const q = fold(query);
  if (!q.trim()) return [];
  const t = fold(text);
  const out: [number, number][] = [];
  for (let at = t.indexOf(q); at >= 0 && out.length < most; at = t.indexOf(q, at + q.length)) {
    out.push([at, at + q.length]);
  }
  return out;
}

/** The piece that holds position `at`, given where each piece starts (in order). */
export function pieceAt(starts: number[], at: number): number {
  let lo = 0;
  let hi = starts.length - 1;
  while (lo < hi) {
    const mid = (lo + hi + 1) >> 1;
    if (starts[mid] <= at) lo = mid;
    else hi = mid - 1;
  }
  return lo;
}

/** What "3 of 12" says, or "No results". Empty while nothing is typed. */
export function countLabel(query: string, count: number, at: number): string {
  if (!query.trim()) return "";
  if (!count) return "No results";
  return `${at + 1} of ${count}${count >= MOST ? "+" : ""}`;
}

/** Text that belongs to the app rather than the conversation: buttons such as
 *  Copy and Show changes, the time under a reply, decorative copies. */
const CHROME = ".msg-actions, .changes-toggle, .modal-actions, .icon-btn, [data-copy], [aria-hidden='true']";

/** Tags that start a new line on screen. A match never runs across one. */
const BLOCKS = new Set(["P", "LI", "PRE", "H1", "H2", "H3", "H4", "H5", "H6", "TD", "TH", "BLOCKQUOTE",
  "DIV", "SUMMARY", "DETAILS", "SECTION", "BUTTON", "TR", "TABLE", "UL", "OL"]);

/** Separates text from different lines in `PageText.text`. Nobody types it. */
const BREAK = "\u0000";

/** The visible text under an element, joined, with the text node behind each piece. */
export interface PageText {
  text: string;
  nodes: Text[];
  starts: number[];
}

/** Whether an element sits in the folded-away part of a closed <details>. */
function folded(el: Element, root: Element): boolean {
  for (let c: Element | null = el; c && c !== root; c = c.parentElement) {
    const p = c.parentElement;
    if (p instanceof HTMLDetailsElement && !p.open && c.tagName !== "SUMMARY") return true;
  }
  return false;
}

export function readPage(root: HTMLElement): PageText {
  const page: PageText = { text: "", nodes: [], starts: [] };
  const shown = new Map<Element, boolean>();
  const isShown = (el: Element) => {
    let v = shown.get(el);
    if (v === undefined) {
      v = !el.closest(CHROME) && !folded(el, root) &&
        (typeof el.checkVisibility === "function" ? el.checkVisibility() : el.getClientRects().length > 0);
      shown.set(el, v);
    }
    return v;
  };
  let lastBlock: Element | null = null;
  const walk = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
  for (let n = walk.nextNode() as Text | null; n; n = walk.nextNode() as Text | null) {
    const el = n.parentElement;
    if (!el || !n.data || !isShown(el)) continue;
    let block: Element | null = el;
    while (block && block !== root && !BLOCKS.has(block.tagName)) block = block.parentElement;
    if (block !== lastBlock && page.text) page.text += BREAK;
    lastBlock = block;
    page.starts.push(page.text.length);
    page.nodes.push(n);
    page.text += n.data;
  }
  return page;
}

/** A match as a range on the page. It can span several text nodes (bold words, code). */
export function toRange(page: PageText, [from, to]: [number, number]): Range {
  const a = pieceAt(page.starts, from);
  const b = pieceAt(page.starts, to - 1);
  const r = document.createRange();
  r.setStart(page.nodes[a], from - page.starts[a]);
  r.setEnd(page.nodes[b], to - page.starts[b]);
  return r;
}

/** Highlights every match, and the current one more strongly. Returns false
 *  where the webview can't highlight text (older macOS); finding still works. */
export function paint(ranges: Range[], current: number): boolean {
  if (typeof Highlight === "undefined" || !("highlights" in CSS)) return false;
  CSS.highlights.set("find", new Highlight(...ranges));
  const now = new Highlight(...(ranges[current] ? [ranges[current]] : []));
  now.priority = 1;
  CSS.highlights.set("find-now", now);
  return true;
}

export function unpaint() {
  if (typeof Highlight === "undefined" || !("highlights" in CSS)) return;
  CSS.highlights.delete("find");
  CSS.highlights.delete("find-now");
}

/** The first match at or below the top of the view, so finding starts where you are. */
export function firstInView(ranges: Range[], box: HTMLElement): number {
  const top = box.getBoundingClientRect().top;
  const i = ranges.findIndex((r) => r.getBoundingClientRect().bottom > top);
  return i < 0 ? 0 : i;
}

/** Scrolls a match into the middle of the view unless it is already well in
 *  sight, including sideways in a wide code block. */
export function reveal(range: Range, box: HTMLElement) {
  for (let el = range.startContainer.parentElement; el && el !== box; el = el.parentElement) {
    if (el.scrollWidth > el.clientWidth + 1) {
      const r = range.getBoundingClientRect();
      const e = el.getBoundingClientRect();
      if (r.left < e.left || r.right > e.right) el.scrollLeft += r.left - e.left - e.width / 3;
    }
  }
  const r = range.getBoundingClientRect();
  const b = box.getBoundingClientRect();
  const margin = Math.min(96, b.height / 4);
  if (r.top < b.top + margin || r.bottom > b.bottom - margin) {
    box.scrollTop += r.top - b.top - b.height / 2 + r.height / 2;
  }
}
