// The text of one file in the code editor. The user types in a plain text
// box whose letters are see-through; under it, the same text is shown in
// colour by highlight.js. Both use the same font and spacing, so they line
// up exactly, and the browser's own editing (undo, selection, the clipboard)
// keeps working.
import { useDeferredValue, useEffect, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent, type RefObject } from "react";
import { editorColours, escapeHTML, highlight, languageOfPath } from "../lib/highlight";

/** Above this size a file is shown without colours, so typing stays quick. */
const colourLimit = 300_000;
/** Above this size the colours catch up a moment after typing. */
const deferLimit = 100_000;
/** The most search matches marked. */
const markLimit = 5000;

export interface CodeHandle {
  focus(): void;
  /** Selects the search match the find bar is on, and puts the cursor there. */
  selectMatch(): void;
  /** The text selected now, if any. */
  selected(): string;
  /** What a phone's keyboard has no keys for. */
  type(text: string): void;
  indent(back: boolean): void;
  undo(redo: boolean): void;
  move(by: number): void;
}

/** Moves the text to a line found by searching the project, selecting the match. */
export interface CodeReveal {
  line: number;
  column: number;
  length: number;
  /** Changes on every request, so the same line can be shown again. */
  n: number;
}

const countLines = (s: string) => {
  let n = 1;
  for (let i = s.indexOf("\n"); i >= 0; i = s.indexOf("\n", i + 1)) n++;
  return n;
};

/** What one press of Tab puts in: what the file already uses, or what its
 *  language usually does. */
function indentUnit(text: string, lang: string): string {
  const lines = text.split("\n", 2000);
  if (lines.some((l) => l.startsWith("\t"))) return "\t";
  let least = 0;
  for (const l of lines) {
    const n = /^ +(?=\S)/.exec(l)?.[0].length ?? 0;
    if (n >= 2 && (!least || n < least)) least = n;
  }
  if (least === 2 || least === 4) return " ".repeat(least);
  if (lang === "go" || lang === "makefile") return "\t";
  return lang === "python" || lang === "rust" || lang === "csharp" || lang === "java" ? "    " : "  ";
}

/** Types text where the cursor is through the browser's own editing, so
 *  Ctrl+Z still undoes it. */
function insert(area: HTMLTextAreaElement, text: string) {
  if (!document.execCommand("insertText", false, text)) {
    area.setRangeText(text, area.selectionStart, area.selectionEnd, "end");
    area.dispatchEvent(new Event("input", { bubbles: true }));
  }
}

/** Where a search matches the text, ignoring letter case. */
function findAll(text: string, query: string): number[] {
  if (!query) return [];
  const hay = text.toLowerCase();
  const q = query.toLowerCase();
  const out: number[] = [];
  for (let i = hay.indexOf(q); i >= 0 && out.length < markLimit; i = hay.indexOf(q, i + q.length)) out.push(i);
  return out;
}

/** Where a line starts, as a character offset in the text. */
function lineStart(text: string, line: number): number {
  let pos = 0;
  for (let n = 1; n < line; n++) {
    const next = text.indexOf("\n", pos);
    if (next < 0) return pos;
    pos = next + 1;
  }
  return pos;
}

export function CodeArea({
  path, text, onChange, onCursor, visible, query, current, onMatches, handle, reveal, onReveal,
}: {
  path: string;
  text: string;
  onChange: (text: string) => void;
  onCursor: (line: number, column: number) => void;
  visible: boolean;
  /** What the find bar looks for, "" when it is closed. */
  query: string;
  /** Which match the find bar is on. */
  current: number;
  onMatches: (count: number) => void;
  handle: RefObject<CodeHandle | null>;
  /** A line from the project-wide search to bring into view. */
  reveal?: CodeReveal;
  onReveal?: () => void;
}) {
  const area = useRef<HTMLTextAreaElement>(null);
  const layer = useRef<HTMLDivElement>(null);
  const sel = useRef<[number, number]>([0, 0]);
  const typed = useRef(text);
  const shownReveal = useRef(onReveal);
  shownReveal.current = onReveal;
  const lang = languageOfPath(path);
  const [unit] = useState(() => indentUnit(text, lang));

  const deferred = useDeferredValue(text);
  const shown = text.length > deferLimit ? deferred : text;
  // The extra line end lets the last, empty line take up room as it does in
  // the text box.
  const html = useMemo(() => (lang && shown.length <= colourLimit ? editorColours(highlight(shown, lang), lang) : escapeHTML(shown)) + "\n", [shown, lang]);
  const lines = useMemo(() => countLines(text), [text]);
  const gutter = useMemo(() => Array.from({ length: lines }, (_, i) => i + 1).join("\n"), [lines]);

  const matches = useMemo(() => findAll(text, query), [text, query]);
  const at = matches.length ? ((current % matches.length) + matches.length) % matches.length : -1;
  useEffect(() => { if (visible) onMatches(matches.length); }, [visible, matches.length, onMatches]);
  const marks = useMemo(() => {
    if (!matches.length) return "";
    let out = "";
    let last = 0;
    matches.forEach((m, i) => {
      out += escapeHTML(text.slice(last, m)) + `<mark${i === at ? ' class="cur"' : ""}>` + escapeHTML(text.slice(m, m + query.length)) + "</mark>";
      last = m + query.length;
    });
    return out + escapeHTML(text.slice(last)) + "\n";
  }, [text, matches, at, query.length]);

  // Bring the match the find bar is on into view.
  useLayoutEffect(() => {
    if (visible && at >= 0) layer.current?.querySelector("mark.cur")?.scrollIntoView({ block: "center", inline: "nearest" });
  }, [visible, at, marks]);

  // Bring a line found by the project-wide search into view and select its
  // match, then let the sidebar forget the request.
  useEffect(() => {
    if (!visible || !reveal) return;
    const a = area.current;
    if (!a) return;
    const start = lineStart(a.value, reveal.line);
    const lineEnd = a.value.indexOf("\n", start);
    const end = lineEnd < 0 ? a.value.length : lineEnd;
    const from = Math.min(start + Math.max(0, reveal.column - 1), end);
    const to = Math.min(from + Math.max(0, reveal.length), end);
    a.focus();
    a.setSelectionRange(from, to);
    const scroller = a.closest<HTMLElement>(".code-scroll");
    if (scroller) {
      const style = getComputedStyle(a);
      const lineHeight = parseFloat(style.lineHeight) || 19;
      const pad = parseFloat(style.paddingTop) || 10;
      scroller.scrollTop = Math.max(0, pad + (reveal.line - 1) * lineHeight - scroller.clientHeight / 2 + lineHeight);
      // Sideways only when the match would be out of sight. Every letter is
      // as wide as any other, and a tab goes on to the next multiple of 4.
      const pen = document.createElement("canvas").getContext("2d")!;
      pen.font = style.font;
      const wide = pen.measureText("0").width;
      let column = 0;
      for (const c of a.value.slice(start, from)) column += c === "\t" ? 4 - column % 4 : 1;
      const left = parseFloat(style.paddingLeft) + column * wide;
      const room = scroller.clientWidth - (scroller.querySelector<HTMLElement>(".code-gutter")?.offsetWidth ?? 0);
      scroller.scrollLeft = left + (to - from + 2) * wide > room ? left - room / 3 : 0;
    }
    shownReveal.current?.();
  }, [visible, reveal]);

  // When the file changed on disk and was loaded again, keep the cursor
  // where it was rather than at the end.
  useLayoutEffect(() => {
    const a = area.current;
    if (!a || text === typed.current) return;
    typed.current = text;
    const [s, e] = sel.current;
    a.setSelectionRange(Math.min(s, text.length), Math.min(e, text.length));
  }, [text]);

  useEffect(() => {
    if (!visible) return;
    handle.current = {
      focus: () => area.current?.focus(),
      selectMatch: () => {
        const a = area.current;
        if (!a) return;
        a.focus();
        if (at >= 0) a.setSelectionRange(matches[at], matches[at] + query.length);
      },
      selected: () => {
        const a = area.current;
        return a ? a.value.slice(a.selectionStart, a.selectionEnd) : "";
      },
      type: (text) => { if (area.current) { area.current.focus(); insert(area.current, text); } },
      indent: (back) => { if (area.current) { area.current.focus(); indent(area.current, back); } },
      undo: (redo) => { area.current?.focus(); document.execCommand(redo ? "redo" : "undo"); },
      move: (by) => {
        const a = area.current;
        if (!a) return;
        a.focus();
        const to = Math.max(0, Math.min(a.value.length, (by < 0 ? a.selectionStart : a.selectionEnd) + by));
        a.setSelectionRange(to, to);
      },
    };
  });

  const report = () => {
    const a = area.current;
    if (!a) return;
    sel.current = [a.selectionStart, a.selectionEnd];
    const pos = a.selectionStart;
    onCursor(countLines(a.value.slice(0, pos)), pos - a.value.lastIndexOf("\n", pos - 1));
  };

  // The line and column on show belong to the file on show.
  useEffect(() => { if (visible) report(); }, [visible]);

  /** What Tab does, and Shift+Tab with back. */
  const indent = (a: HTMLTextAreaElement, back: boolean) => {
    const { selectionStart: s, selectionEnd: end, value: v } = a;
    const several = v.slice(s, end).includes("\n");
    if (!back && !several) return insert(a, unit);
    // Indent or outdent every line the selection touches.
    const from = v.lastIndexOf("\n", s - 1) + 1;
    const to = several && v[end - 1] === "\n" ? end - 1 : end;
    const stop = v.indexOf("\n", to) < 0 ? v.length : v.indexOf("\n", to);
    const block = v.slice(from, stop);
    const changed = block.split("\n").map((l) => {
      if (!back) return l ? unit + l : l;
      if (l.startsWith("\t")) return l.slice(1);
      return l.slice(Math.min(/^ */.exec(l)![0].length, unit === "\t" ? 4 : unit.length));
    }).join("\n");
    if (changed === block) return;
    a.setSelectionRange(from, stop);
    insert(a, changed);
    if (several) a.setSelectionRange(from, from + changed.length);
    else a.setSelectionRange(Math.max(from, s - block.length + changed.length), Math.max(from, end - block.length + changed.length));
  };

  const onKey = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    const a = e.currentTarget;
    if (e.ctrlKey || e.metaKey || e.altKey) return;
    if (e.key === "Tab") {
      e.preventDefault();
      indent(a, e.shiftKey);
      return;
    }
    if (e.key === "Enter" && !e.shiftKey) {
      // Start the new line as far in as this one, and a step further after
      // an opening bracket or a colon.
      e.preventDefault();
      const { selectionStart: s, value: v } = a;
      const line = v.slice(v.lastIndexOf("\n", s - 1) + 1, s);
      const indent = /^[\t ]*/.exec(line)![0];
      const last = line.trimEnd().slice(-1);
      insert(a, "\n" + indent + (last && "{[(:".includes(last) ? unit : ""));
    }
  };

  return (
    <div className="code-scroll" style={{ display: visible ? undefined : "none" }}>
      <div className="code-grid">
        <div className="code-gutter" aria-hidden>{gutter}</div>
        <div className="code-layer" ref={layer}>
          {marks && <pre className="code-marks" aria-hidden dangerouslySetInnerHTML={{ __html: marks }} />}
          <pre className={`code-colour hljs ${lang ? `lang-${lang}` : ""}`} aria-hidden dangerouslySetInnerHTML={{ __html: html }} />
          <textarea
            ref={area}
            className="code-input"
            value={text}
            wrap="off"
            spellCheck={false}
            autoCapitalize="off"
            autoComplete="off"
            autoCorrect="off"
            aria-label={`Text of ${path}`}
            onChange={(e) => { typed.current = e.target.value; onChange(e.target.value); }}
            onKeyDown={onKey}
            onSelect={report}
            onFocus={report}
          />
        </div>
      </div>
    </div>
  );
}
