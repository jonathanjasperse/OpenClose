// The find box for the open chat. Ctrl+F (Cmd+F on a Mac) opens it, Enter and
// Shift+Enter step through the matches, Escape closes it.
import { useEffect, useRef, useState, type RefObject } from "react";
import { countLabel, firstInView, paint, positions, readPage, reveal, toRange, unpaint } from "../lib/find";
import { IChevron, IClose, ISearch } from "./Icons";

/** A short bit of selected text, offered as the search when the box opens. */
function selectedText(): string {
  const s = window.getSelection()?.toString().trim() ?? "";
  return s.length <= 80 && !s.includes("\n") ? s : "";
}

/** `open` goes up with each Ctrl+F, `scope` names the chat being searched,
 *  `box` is the scrolling chat. */
export function FindBar({ open, scope, box, onClose }: {
  open: number; scope: string; box: RefObject<HTMLDivElement | null>; onClose: () => void;
}) {
  const input = useRef<HTMLInputElement>(null);
  const [query, setQuery] = useState(selectedText);
  const [found, setFound] = useState({ count: 0, at: 0 });
  const ranges = useRef<Range[]>([]);
  const at = useRef(0);
  // Where the cursor was, to put it back on close.
  const before = useRef(document.activeElement as HTMLElement | null);

  // Each Ctrl+F puts the cursor in the box with its words selected, and text
  // selected in the chat becomes the search.
  useEffect(() => {
    const picked = selectedText();
    if (picked) setQuery(picked);
    input.current?.focus();
    input.current?.select();
  }, [open]);

  // Search when the words or the chat change, and again whenever the chat
  // changes on screen: a reply streaming in, a thought card opening.
  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const run = (fresh: boolean) => {
      const page = readPage(el);
      ranges.current = positions(page.text, query).map((p) => toRange(page, p));
      const n = ranges.current.length;
      at.current = fresh ? firstInView(ranges.current, el) : Math.min(at.current, Math.max(n - 1, 0));
      paint(ranges.current, at.current);
      setFound({ count: n, at: at.current });
      if (fresh && n) reveal(ranges.current[at.current], el);
    };
    run(true);
    let timer = 0;
    const watch = new MutationObserver(() => {
      window.clearTimeout(timer);
      timer = window.setTimeout(() => run(false), 120);
    });
    watch.observe(el, { childList: true, subtree: true, characterData: true, attributes: true, attributeFilter: ["open"] });
    return () => {
      watch.disconnect();
      window.clearTimeout(timer);
    };
  }, [query, scope, box]);

  useEffect(() => unpaint, []);

  // Escape also closes the box after clicking into the chat. Not from the
  // message box, where Escape cancels dictation.
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      const at = document.activeElement;
      if (e.key === "Escape" && !e.defaultPrevented && (at === document.body || (at && box.current?.contains(at)))) close();
    };
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  });

  const step = (by: number) => {
    const n = ranges.current.length;
    const el = box.current;
    if (!n || !el) return;
    at.current = (at.current + by + n) % n;
    paint(ranges.current, at.current);
    setFound({ count: n, at: at.current });
    reveal(ranges.current[at.current], el);
  };
  const close = () => {
    const back = before.current;
    onClose();
    if (back?.isConnected) back.focus({ preventScroll: true });
  };

  const label = countLabel(query, found.count, found.at);
  return <div className="find-bar" role="search">
    <ISearch size={15} aria-hidden="true" />
    <input ref={input} value={query} placeholder="Find in this chat" aria-label="Find in this chat" spellCheck={false}
      onChange={(e) => setQuery(e.target.value)}
      onKeyDown={(e) => {
        if (e.key === "Enter") {
          e.preventDefault();
          step(e.shiftKey ? -1 : 1);
        } else if (e.key === "Escape") {
          e.preventDefault();
          e.stopPropagation();
          close();
        }
      }} />
    <span className="find-count" aria-live="polite">{label}</span>
    <button className="icon-btn" aria-label="Previous match" title="Previous (Shift+Enter)" disabled={!found.count} onClick={() => step(-1)}>
      <IChevron size={16} className="up" />
    </button>
    <button className="icon-btn" aria-label="Next match" title="Next (Enter)" disabled={!found.count} onClick={() => step(1)}>
      <IChevron size={16} />
    </button>
    <button className="icon-btn" aria-label="Close" title="Close (Esc)" onClick={close}><IClose size={15} /></button>
  </div>;
}
