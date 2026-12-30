// The code editor window: the files of one project folder on the left, and
// the file the user opened on the right, where they can read and change it.
// It is a window of its own (see editor.go), opened from a coding chat.
import { useCallback, useEffect, useMemo, useRef, useState, type KeyboardEvent as KeyEvent, type MouseEvent as ClickEvent, type ReactNode } from "react";
import { editorApi, errText, on, win } from "../lib/api";
import { size } from "../lib/format";
import { languageOfPath } from "../lib/highlight";
import { setTheme } from "../lib/theme";
import { buildTree, filterTree, markMatch, parentsOf, type TreeNode } from "../lib/tree";
import type { EditorInfo, FileView, SearchHit } from "../lib/types";
import { CodeArea, type CodeHandle, type CodeReveal } from "./CodeArea";
import { MarkdownView } from "./MarkdownView";
import { FileIcon, FolderIcon } from "./FileIcons";
import { IChevron, IClose, IFilePlus, IFolderPlus, IMax, IMin, ISearch } from "./Icons";
import { Menu, Toasts, type Toast } from "./Popover";

/** An open file. */
interface Tab {
  path: string;
  view?: FileView; // not there yet while the file loads
  error?: string;
  text: string; // what is in the editor
  saved: string; // the text as it is on disk, when loaded or last saved
  version: string; // the file's version on disk that `saved` matches
  /** The file changed or went away on disk while it had unsaved changes. */
  outside?: "changed" | "gone";
  /** The version on disk the user chose to keep their own changes over. */
  kept?: string;
  /** A markdown file shown as a finished page rather than as text. */
  reading?: boolean;
}

const isMarkdown = (path: string) => languageOfPath(path) === "markdown";

type Ask = { kind: "tab"; path: string } | { kind: "conflict"; path: string } | { kind: "quit" };

const unsaved = (t: Tab) => t.view?.kind === "text" && t.text !== t.saved;
const nameOf = (path: string) => path.slice(path.lastIndexOf("/") + 1);
const folderOf = (path: string) => path.slice(0, Math.max(0, path.lastIndexOf("/")));

/** Marks every place a search matches a line, ignoring case. */
function markText(text: string, query: string) {
  const q = query.trim().toLowerCase();
  if (!q) return text;
  const low = text.toLowerCase();
  const out: ReactNode[] = [];
  let last = 0;
  for (let at = low.indexOf(q); at >= 0; at = low.indexOf(q, at + q.length)) {
    if (at > last) out.push(text.slice(last, at));
    out.push(<mark key={at}>{text.slice(at, at + q.length)}</mark>);
    last = at + q.length;
  }
  if (last === 0) return text;
  if (last < text.length) out.push(text.slice(last));
  return out;
}

const languageNames: Record<string, string> = {
  typescript: "TypeScript", javascript: "JavaScript", css: "CSS", scss: "SCSS", less: "Less", json: "JSON",
  python: "Python", go: "Go", rust: "Rust", ruby: "Ruby", php: "PHP", lua: "Lua", c: "C", cpp: "C++", csharp: "C#",
  java: "Java", kotlin: "Kotlin", swift: "Swift", bash: "Shell script", powershell: "PowerShell", sql: "SQL",
  yaml: "YAML", ini: "Settings", markdown: "Markdown", cmake: "CMake", makefile: "Makefile", diff: "Changes", dockerfile: "Dockerfile",
};

function languageName(path: string): string {
  const lang = languageOfPath(path);
  if (lang === "xml") return /\.html?$/i.test(path) ? "HTML" : /\.vue$/i.test(path) ? "Vue" : "XML";
  return languageNames[lang] ?? "Plain text";
}

const ICollapse = ({ size: s = 16 }: { size?: number }) => (
  <svg width={s} height={s} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={1.8} strokeLinecap="round" strokeLinejoin="round" aria-hidden>
    <path d="m7 20 5-5 5 5M7 4l5 5 5-5" />
  </svg>
);

export function EditorWindow() {
  const [info, setInfo] = useState<EditorInfo | null>(null);
  const [fatal, setFatal] = useState("");
  const [tree, setTree] = useState<TreeNode[] | null>(null);
  const [files, setFiles] = useState<Set<string>>(new Set());
  const [treeMore, setTreeMore] = useState(false);
  const [expanded, setExpanded] = useState<Set<string>>(new Set());
  const [query, setQuery] = useState("");
  // Folders the user opened or closed by hand while searching.
  const [flipped, setFlipped] = useState<Set<string>>(new Set());
  // Lines the project-wide text search found, grouped by file.
  const [hits, setHits] = useState<SearchHit[]>([]);
  const [hitsMore, setHitsMore] = useState(false);
  const [hitQuery, setHitQuery] = useState("");
  const [searchingFiles, setSearchingFiles] = useState(false);
  // A line to bring into view when a search result is clicked.
  const [hitReveal, setHitReveal] = useState<(CodeReveal & { path: string }) | null>(null);
  const revealSeq = useRef(0);
  const [tabs, setTabs] = useState<Tab[]>([]);
  const [active, setActive] = useState<string | null>(null);
  const [menu, setMenu] = useState<{ x: number; y: number; node: TreeNode } | null>(null);
  const [cursor, setCursor] = useState({ line: 1, column: 1 });
  const [find, setFind] = useState<{ query: string; at: number } | null>(null);
  const [matches, setMatches] = useState(0);
  const [ask, setAsk] = useState<Ask | null>(null);
  const [toasts, setToasts] = useState<Toast[]>([]);
  const [side, setSide] = useState(280);
  // The row last clicked in the file list. New files and folders go in it,
  // or next to it when it is a file.
  const [picked, setPicked] = useState<{ path: string; dir: boolean } | null>(null);
  // A new file or folder being named, in a box in the file list.
  const [making, setMaking] = useState<{ parent: string; folder: boolean; name: string; error: string } | null>(null);
  const makingBusy = useRef(false);

  const tabsRef = useRef(tabs);
  tabsRef.current = tabs;
  const activeRef = useRef(active);
  activeRef.current = active;
  const saving = useRef(new Set<string>());
  const treeSig = useRef("");
  const code = useRef<CodeHandle | null>(null);
  const search = useRef<HTMLInputElement>(null);
  const findBox = useRef<HTMLInputElement>(null);
  const treeBox = useRef<HTMLDivElement>(null);
  const tabStrip = useRef<HTMLDivElement>(null);
  // A thin scrollbar over the top of the row of tabs, as in VS Code, shown
  // when there are more tabs than fit.
  const [tabBar, setTabBar] = useState({ left: 0, width: 0 });
  const [dragging, setDragging] = useState<string | null>(null);

  const mac = (info?.platform ?? (/Mac/.test(navigator.platform) ? "darwin" : "")) === "darwin";

  const toast = useCallback((text: string, kind: Toast["kind"] = "error") => {
    const id = Date.now() + Math.random();
    setToasts((t) => [...t, { id, text, kind }]);
    setTimeout(() => setToasts((t) => t.filter((x) => x.id !== id)), kind === "error" ? 15000 : 4000);
  }, []);

  // Puts a tab at a new place in the row of tabs.
  const placeTab = (path: string, to: number) =>
    setTabs((ts) => {
      const from = ts.findIndex((t) => t.path === path);
      if (from < 0 || to < 0 || to >= ts.length || to === from) return ts;
      const next = [...ts];
      next.splice(to, 0, ...next.splice(from, 1));
      return next;
    });

  // Dragging a tab sideways moves it. It swaps places with a neighbour once
  // the pointer passes the middle of that tab, and the row scrolls when the
  // pointer nears either end.
  const startTabDrag = (e: ClickEvent, path: string) => {
    if (e.button !== 0 || (e.target as HTMLElement).closest(".ed-tab-close")) return;
    const x0 = e.clientX;
    let moving = false;
    const move = (ev: MouseEvent) => {
      const strip = tabStrip.current;
      if (!strip) return;
      if (!moving) {
        if (Math.abs(ev.clientX - x0) < 5) return;
        moving = true;
        setDragging(path);
        setActive(path);
      }
      const box = strip.getBoundingClientRect();
      if (ev.clientX < box.left + 30) strip.scrollLeft -= 14;
      else if (ev.clientX > box.right - 30) strip.scrollLeft += 14;
      const els = [...strip.querySelectorAll<HTMLElement>("[data-tab]")];
      const from = els.findIndex((el) => el.dataset.tab === path);
      if (from < 0) return;
      let to = from;
      els.forEach((el, i) => {
        const r = el.getBoundingClientRect();
        const mid = r.left + r.width / 2;
        if (i < from && ev.clientX < mid) to = Math.min(to, i);
        if (i > from && ev.clientX > mid) to = Math.max(to, i);
      });
      if (to !== from) placeTab(path, to);
    };
    const up = () => {
      window.removeEventListener("mousemove", move);
      window.removeEventListener("mouseup", up);
      if (moving) setDragging(null);
    };
    window.addEventListener("mousemove", move);
    window.addEventListener("mouseup", up);
  };

  // Keeps the tab row's scrollbar in step with the row.
  const measureTabs = useCallback(() => {
    const strip = tabStrip.current;
    if (!strip || strip.scrollWidth <= strip.clientWidth + 1) { setTabBar((b) => (b.width ? { left: 0, width: 0 } : b)); return; }
    const width = Math.max(30, (strip.clientWidth * strip.clientWidth) / strip.scrollWidth);
    const left = (strip.scrollLeft / (strip.scrollWidth - strip.clientWidth)) * (strip.clientWidth - width);
    setTabBar((b) => (b.left === left && b.width === width ? b : { left, width }));
  }, []);
  useEffect(() => {
    const strip = tabStrip.current;
    if (!strip) return;
    const seen = new ResizeObserver(measureTabs);
    seen.observe(strip);
    return () => seen.disconnect();
  }, [measureTabs, tabs.length > 0]);
  // The open tab is always in view.
  useEffect(() => {
    if (!active) return;
    tabStrip.current?.querySelector<HTMLElement>(`[data-tab="${CSS.escape(active)}"]`)?.scrollIntoView({ block: "nearest", inline: "nearest" });
    measureTabs();
  }, [active, tabs.length, measureTabs]);
  // Dragging the scrollbar moves along the row.
  const dragTabBar = (e: ClickEvent) => {
    e.preventDefault();
    const strip = tabStrip.current;
    if (!strip) return;
    const x0 = e.clientX, start = strip.scrollLeft;
    const ratio = (strip.scrollWidth - strip.clientWidth) / Math.max(1, strip.clientWidth - tabBar.width);
    const move = (ev: MouseEvent) => { strip.scrollLeft = start + (ev.clientX - x0) * ratio; };
    const up = () => { window.removeEventListener("mousemove", move); window.removeEventListener("mouseup", up); };
    window.addEventListener("mousemove", move);
    window.addEventListener("mouseup", up);
  };

  const patch = (path: string, change: Partial<Tab>) =>
    setTabs((ts) => ts.map((t) => (t.path === path ? { ...t, ...change } : t)));

  // ---- the file list
  const loadTree = useCallback(async () => {
    try {
      const t = await editorApi.tree();
      const items = t.items ?? [];
      // Only rebuild when something changed, so the list doesn't flicker.
      const sig = (t.more ? "+" : "") + items.map((i) => (i.dir ? "/" : "") + i.path).join("\n");
      if (sig === treeSig.current) return;
      treeSig.current = sig;
      setTree(buildTree(items));
      setFiles(new Set(items.filter((i) => !i.dir).map((i) => i.path)));
      setTreeMore(t.more);
    } catch (e) {
      setFatal(errText(e));
    }
  }, []);

  useEffect(() => {
    editorApi.info().then(setInfo).catch((e) => setFatal(errText(e)));
    loadTree();
  }, [loadTree]);

  // ---- files
  const load = useCallback(async (path: string) => {
    try {
      const v = await editorApi.read(path);
      patch(path, { view: v, error: undefined, text: v.text ?? "", saved: v.text ?? "", version: v.version ?? "", outside: undefined, kept: undefined });
    } catch (e) {
      patch(path, { error: errText(e) });
    }
  }, []);

  const openFile = (path: string, at?: { line: number; column: number; length: number }) => {
    setActive(path);
    setCursor({ line: 1, column: 1 });
    const open = tabsRef.current.some((t) => t.path === path);
    if (!open) {
      setTabs((ts) => [...ts, { path, text: "", saved: "", version: "", reading: at ? false : isMarkdown(path) }]);
      load(path);
    } else if (at) {
      // A match in a markdown page is in its text, not the finished page.
      patch(path, { reading: false });
    }
    if (at) setHitReveal({ path, ...at, n: ++revealSeq.current });
    // Keep its folders open for when the search is cleared.
    if (query) setExpanded((x) => new Set([...x, ...parentsOf(path)]));
  };

  /** Saves a file. False when it wasn't saved: it changed on disk (the user
   *  is asked what to do) or writing failed. */
  const save = useCallback(async (path: string, force = false): Promise<boolean> => {
    const t = tabsRef.current.find((x) => x.path === path);
    if (!t || t.view?.kind !== "text") return true;
    const text = t.text;
    saving.current.add(path);
    try {
      const r = await editorApi.save(path, text, t.version, force);
      if (r.changed) {
        setAsk({ kind: "conflict", path });
        return false;
      }
      patch(path, { saved: text, version: r.version, outside: undefined, kept: undefined });
      return true;
    } catch (e) {
      toast(errText(e));
      return false;
    } finally {
      saving.current.delete(path);
    }
  }, [toast]);

  const closeTab = (path: string, force = false) => {
    const list = tabsRef.current;
    const t = list.find((x) => x.path === path);
    if (!t) return;
    if (!force && unsaved(t)) {
      setActive(path);
      setAsk({ kind: "tab", path });
      return;
    }
    const i = list.indexOf(t);
    const rest = list.filter((x) => x !== t);
    setTabs(rest);
    if (activeRef.current === path) setActive(rest[Math.min(i, rest.length - 1)]?.path ?? null);
  };

  // Closing the window asks first when files have changes that aren't saved.
  const anyUnsaved = tabs.some(unsaved);
  useEffect(() => { editorApi.setUnsaved(anyUnsaved).catch(() => {}); }, [anyUnsaved]);
  useEffect(() => on("close-requested", () => setAsk({ kind: "quit" })), []);
  const requestClose = () => (tabsRef.current.some(unsaved) ? setAsk({ kind: "quit" }) : win.quit());

  const saveAllAndClose = async () => {
    setAsk(null);
    for (const t of tabsRef.current.filter(unsaved)) {
      if (!(await save(t.path))) return;
    }
    editorApi.close();
  };

  // ---- keeping up with changes on disk, such as the AI's
  useEffect(() => {
    let tick = 0;
    const check = async (now: boolean) => {
      if (document.visibilityState !== "visible") return;
      if (now || tick++ % 2 === 0) loadTree();
      for (const t of tabsRef.current) {
        if (!t.version || saving.current.has(t.path)) continue;
        const v = await editorApi.version(t.path).catch(() => t.version);
        const cur = tabsRef.current.find((x) => x.path === t.path);
        if (!cur || cur.version !== t.version || saving.current.has(t.path) || v === cur.version || v === cur.kept) continue;
        if (!v) {
          if (cur.outside !== "gone") patch(t.path, { outside: "gone" });
        } else if (unsaved(cur)) {
          if (cur.outside !== "changed") patch(t.path, { outside: "changed" });
        } else {
          load(t.path);
        }
      }
    };
    const id = setInterval(() => check(false), 3000);
    const focus = () => {
      check(true);
      editorApi.light().then((light) => setTheme(light ? "light" : "")).catch(() => {});
    };
    window.addEventListener("focus", focus);
    return () => { clearInterval(id); window.removeEventListener("focus", focus); };
  }, [loadTree, load]);

  // ---- keys
  const current = tabs.find((t) => t.path === active) ?? null;
  const reading = current?.view?.kind === "text" && !!current.reading;
  const textOpen = current?.view?.kind === "text" && !reading;
  // Switches a markdown file between its finished page and its text.
  const setReading = (path: string, on: boolean) => patch(path, { reading: on });
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      const mod = e.ctrlKey || e.metaKey;
      if (!mod) return;
      const k = e.key.toLowerCase();
      if ((k === "pageup" || k === "pagedown") && e.shiftKey && activeRef.current) {
        // Ctrl+Shift+Page Up or Down moves the open tab, for the keyboard.
        e.preventDefault();
        const at = tabsRef.current.findIndex((t) => t.path === activeRef.current);
        placeTab(activeRef.current, at + (k === "pageup" ? -1 : 1));
      } else if (k === "s") {
        e.preventDefault();
        if (activeRef.current) save(activeRef.current);
      } else if (k === "e" && current && isMarkdown(current.path) && current.view?.kind === "text") {
        // Ctrl+E switches a markdown file between reading and editing, as in Obsidian.
        e.preventDefault();
        setReading(current.path, !current.reading);
      } else if (k === "f" && reading && current) {
        // Find works on the text, so it switches to editing.
        e.preventDefault();
        setReading(current.path, false);
        setFind({ query: "", at: 0 });
        setTimeout(() => findBox.current?.focus(), 0);
      } else if (k === "f") {
        // Find in the open file, or else in the file list. The webview's
        // own find bar never opens.
        e.preventDefault();
        if (!textOpen) { search.current?.focus(); return; }
        const picked = code.current?.selected() ?? "";
        setFind((f) => ({ query: picked && !picked.includes("\n") ? picked : f?.query ?? "", at: 0 }));
        setTimeout(() => findBox.current?.select(), 0);
      } else if (k === "w" && activeRef.current) {
        e.preventDefault();
        closeTab(activeRef.current);
      }
    };
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  });

  const onMatches = useCallback((n: number) => setMatches(n), []);
  const closeFind = (select: boolean) => {
    if (select) code.current?.selectMatch();
    else code.current?.focus();
    setFind(null);
  };

  // ---- the tree's rows
  const filtered = useMemo(() => filterTree(tree ?? [], query), [tree, query]);
  const searching = query.trim() !== "";

  // Search inside the project's files too, once the typing pauses.
  useEffect(() => {
    const q = query.trim();
    setHits([]);
    setHitsMore(false);
    setHitQuery("");
    if (!q) { setSearchingFiles(false); return; }
    let alive = true;
    setSearchingFiles(true);
    const id = setTimeout(() => {
      editorApi.search(q).then((r) => {
        if (!alive) return;
        setHits(r.hits ?? []);
        setHitsMore(!!r.more);
        setHitQuery(q);
        setSearchingFiles(false);
      }).catch((e) => {
        if (!alive) return;
        setHitQuery(q);
        setSearchingFiles(false);
        toast(errText(e));
      });
    }, 180);
    return () => { alive = false; clearTimeout(id); };
  }, [query, tree, toast]);

  const hitGroups = useMemo(() => {
    const groups: { path: string; hits: SearchHit[] }[] = [];
    for (const h of hits) {
      const last = groups[groups.length - 1];
      if (last?.path === h.path) last.hits.push(h);
      else groups.push({ path: h.path, hits: [h] });
    }
    return groups;
  }, [hits]);
  useEffect(() => setFlipped(new Set()), [query]);
  const isOpen = (path: string) => (searching ? filtered.open.has(path) !== flipped.has(path) : expanded.has(path));
  const toggle = (path: string) => {
    const flip = (s: Set<string>) => { const n = new Set(s); if (n.has(path)) n.delete(path); else n.add(path); return n; };
    if (searching) setFlipped(flip);
    else setExpanded(flip);
  };
  const rows: { node: TreeNode; depth: number }[] = [];
  const addRows = (list: TreeNode[], depth: number) => {
    for (const node of list) {
      rows.push({ node, depth });
      if (node.dir && isOpen(node.path)) addRows(node.children, depth + 1);
    }
  };
  addRows(filtered.nodes, 0);

  const rowKey = (e: KeyEvent<HTMLDivElement>) => {
    const el = (e.target as HTMLElement).closest<HTMLElement>("[data-row]");
    if (!el) return;
    const i = Number(el.dataset.row);
    const go = (j: number) => treeBox.current?.querySelector<HTMLElement>(`[data-row="${j}"]`)?.focus();
    const { node, depth } = rows[i];
    if (e.key === "ArrowDown") { e.preventDefault(); go(i + 1); }
    else if (e.key === "ArrowUp") { e.preventDefault(); if (i === 0) search.current?.focus(); else go(i - 1); }
    else if (e.key === "ArrowRight" && node.dir) { e.preventDefault(); if (!isOpen(node.path)) toggle(node.path); else go(i + 1); }
    else if (e.key === "ArrowLeft") {
      e.preventDefault();
      if (node.dir && isOpen(node.path)) toggle(node.path);
      else for (let j = i - 1; j >= 0; j--) if (rows[j].depth < depth) { go(j); break; }
    }
  };

  // ---- new files and folders
  // Opens a box in the file list to name a new file or folder in parent
  // ("" is the project itself), opening the folders above it.
  const startNew = (folder: boolean, parent = picked ? (picked.dir ? picked.path : folderOf(picked.path)) : active ? folderOf(active) : "") => {
    setQuery("");
    if (parent) setExpanded((s) => new Set([...s, ...parentsOf(parent), parent]));
    setMaking({ parent, folder, name: "", error: "" });
  };
  // Makes it. After Enter a mistake is shown under the box to fix; after
  // clicking away it is shown as a message and the box closes.
  const finishNew = async (stay: boolean) => {
    const m = making;
    if (!m || makingBusy.current) return;
    if (!m.name.trim()) { setMaking(null); return; }
    makingBusy.current = true;
    try {
      const path = await editorApi.create((m.parent ? m.parent + "/" : "") + m.name, m.folder);
      setMaking(null);
      await loadTree();
      setExpanded((s) => new Set([...s, ...parentsOf(path)]));
      setPicked({ path, dir: m.folder });
      if (!m.folder) openFile(path);
    } catch (e) {
      if (stay) setMaking({ ...m, error: errText(e) });
      else { setMaking(null); toast(errText(e)); }
    } finally {
      makingBusy.current = false;
    }
  };
  const newBox = (depth: number) => making && (
    <div key="new-item" className="tree-new" style={{ paddingLeft: 8 + depth * 12 }}>
      <div className="tree-new-row">
        <span className="tree-chev" />
        {making.folder ? <FolderIcon open={false} size={14} /> : <FileIcon name={making.name.trim() || "new"} size={14} />}
        <input autoFocus value={making.name} spellCheck={false} aria-invalid={!!making.error}
          aria-label={making.folder ? "Name of the new folder" : "Name of the new file"}
          placeholder={making.folder ? "Folder name" : "File name"}
          onChange={(e) => setMaking({ ...making, name: e.target.value, error: "" })}
          onKeyDown={(e) => {
            if (e.key === "Enter") { e.preventDefault(); finishNew(true); }
            if (e.key === "Escape") { e.preventDefault(); setMaking(null); }
          }}
          onBlur={() => finishNew(false)} />
      </div>
      {making.error && <p className="tree-new-error" role="alert">{making.error}</p>}
    </div>
  );

  const rightClick = (e: ClickEvent, node: TreeNode) => {
    e.preventDefault();
    setMenu({ x: e.clientX, y: e.clientY, node });
  };

  const reveal = (path: string) => editorApi.reveal(path).catch((e) => toast(errText(e)));
  const showIn = mac ? "Show in Finder" : "Open file location";

  // Tabs whose names are the same also show their folder.
  const twins = useMemo(() => {
    const seen = new Map<string, number>();
    tabs.forEach((t) => seen.set(nameOf(t.path), (seen.get(nameOf(t.path)) ?? 0) + 1));
    return seen;
  }, [tabs]);

  const startResize = (e: ClickEvent) => {
    e.preventDefault();
    const x0 = e.clientX;
    const w0 = side;
    const move = (m: MouseEvent) => setSide(Math.max(180, Math.min(600, w0 + m.clientX - x0)));
    const up = () => { window.removeEventListener("mousemove", move); window.removeEventListener("mouseup", up); };
    window.addEventListener("mousemove", move);
    window.addEventListener("mouseup", up);
  };

  const title = (active ? nameOf(active) + " — " : "") + (info?.name || "Code editor");
  const asked = ask && ask.kind !== "quit" ? nameOf(ask.path) : "";

  return (
    <div className="app editor-app">
      <div className={`titlebar ${mac ? "mac" : ""}`} onDoubleClick={() => !mac && win.toggleMaximise()}>
        <div className="center"><span className="center-title">{title}</span></div>
        {!mac && (
          <div className="win-controls" onDoubleClick={(e) => e.stopPropagation()}>
            <button onClick={() => win.minimise()} aria-label="Minimize"><IMin size={16} /></button>
            <button onClick={() => win.toggleMaximise()} aria-label="Maximize"><IMax size={13} /></button>
            <button className="close" onClick={requestClose} aria-label="Close"><IClose size={16} /></button>
          </div>
        )}
        {mac && <div style={{ width: 12 }} />}
      </div>

      <div className="ed-body" style={{ gridTemplateColumns: `${side}px 4px 1fr` }}>
        <aside className="ed-side">
          <div className="ed-side-head">
            <span className="ed-folder" title={info?.name}>{info?.name ?? ""}</span>
            <span className="ed-side-tools">
            <button className="icon-btn" onClick={() => startNew(false)} disabled={!!fatal || !tree}
              title="New file" aria-label="New file"><IFilePlus size={15} /></button>
            <button className="icon-btn" onClick={() => startNew(true)} disabled={!!fatal || !tree}
              title="New folder" aria-label="New folder"><IFolderPlus size={15} /></button>
            <button className="icon-btn" onClick={() => { setExpanded(new Set()); setFlipped(new Set()); }}
              title="Close all folders" aria-label="Close all folders"><ICollapse size={15} /></button>
            </span>
          </div>
          <label className="side-search ed-search">
            <ISearch size={15} />
            <input ref={search} value={query} placeholder="Search files and text" aria-label="Search files and text" spellCheck={false}
              onChange={(e) => setQuery(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Escape") setQuery("");
                if (e.key === "ArrowDown") { e.preventDefault(); treeBox.current?.querySelector<HTMLElement>('[data-row="0"], [data-hit]')?.focus(); }
              }} />
            {query && <button className="ed-clear" onClick={() => { setQuery(""); search.current?.focus(); }} aria-label="Clear the search"><IClose size={13} /></button>}
          </label>
          <div className="ed-tree" ref={treeBox}>
            {fatal && <p className="ed-note">{fatal}</p>}
            {!fatal && tree && tree.length === 0 && !making && <p className="ed-note">This folder is empty.</p>}
            {!fatal && searching && tree && tree.length > 0 && rows.length === 0 && !searchingFiles && hitGroups.length === 0
              && <p className="ed-note">No files or text match “{query.trim()}”.</p>}
            <div role="tree" aria-label="Files" onKeyDown={rowKey}>
              {making?.parent === "" && newBox(0)}
              {rows.map(({ node, depth }, i) => {
                const open = node.dir && isOpen(node.path);
                const [before, hit, after] = searching ? markMatch(node.name, query) : [node.name, "", ""];
                return [
                  <button key={node.path} data-row={i} role="treeitem" aria-expanded={node.dir ? open : undefined}
                    aria-selected={node.path === active}
                    className={`tree-row ${node.path === active ? "active" : ""}`} style={{ paddingLeft: 8 + depth * 12 }}
                    onClick={() => { setPicked({ path: node.path, dir: node.dir }); if (node.dir) toggle(node.path); else openFile(node.path); }}
                    onContextMenu={(e) => rightClick(e, node)} title={node.path}>
                    <span className={`tree-chev ${open ? "open" : ""}`}>{node.dir && <IChevron size={12} />}</span>
                    {node.dir ? <FolderIcon open={open} size={14} /> : <FileIcon name={node.name} size={14} />}
                    <span className="tree-name">{before}{hit && <mark>{hit}</mark>}{after}</span>
                  </button>,
                  making && making.parent === node.path && newBox(depth + 1),
                ];
              })}
            </div>
            {searching && filtered.more && <p className="ed-note">Showing the first {filtered.count} matches. Type more to narrow it down.</p>}
            {!searching && treeMore && <p className="ed-note">This folder holds more files than can be listed. Search to find the others.</p>}
            {searching && (searchingFiles || hitGroups.length > 0) && (
              <div className="ed-hits" aria-label="Matches in file contents">
                {hitGroups.length > 0 && (
                  <p className="ed-section">
                    <span>In files</span>
                    <span className="ed-section-count">{hits.length}{hitsMore ? "+" : ""}</span>
                  </p>
                )}
                {hitGroups.map((g) => (
                  <div key={g.path} className="ed-hit-group">
                    <button type="button" className="ed-hit-file" title={g.path}
                      onClick={() => {
                        const h = g.hits[0];
                        openFile(g.path, { line: h.line, column: h.column, length: hitQuery.length });
                      }}>
                      <FileIcon name={nameOf(g.path)} size={13} />
                      <span>{g.path}</span>
                    </button>
                    {g.hits.map((h) => (
                      <button type="button" key={`${h.line}:${h.column}`} className="ed-hit" data-hit
                        title={`Line ${h.line}`}
                        onClick={() => openFile(h.path, { line: h.line, column: h.column, length: hitQuery.length })}>
                        <span className="ed-hit-line">{h.line}</span>
                        <span className="ed-hit-text">{markText(h.text, hitQuery)}</span>
                      </button>
                    ))}
                  </div>
                ))}
                {searchingFiles && <p className="ed-note">Searching files…</p>}
                {!searchingFiles && hitsMore && <p className="ed-note">Showing the first {hits.length} matches. Type more to narrow it down.</p>}
              </div>
            )}
          </div>
        </aside>

        <div className="ed-resize" onMouseDown={startResize} aria-hidden />

        <main className="ed-main">
          {tabs.length > 0 && (
            <div className="ed-tabbar">
            <div className={`ed-tabs ${dragging ? "dragging" : ""}`} role="tablist" ref={tabStrip} onScroll={measureTabs}
              // The mouse wheel moves along the row, as there is nothing to scroll up or down.
              onWheel={(e) => { if (!e.shiftKey && Math.abs(e.deltaY) > Math.abs(e.deltaX)) e.currentTarget.scrollLeft += e.deltaY; }}>
              {tabs.map((t) => {
                const name = nameOf(t.path);
                const dir = t.path.includes("/") ? t.path.slice(0, t.path.lastIndexOf("/")) : "";
                return (
                  <div key={t.path} data-tab={t.path} title={t.path}
                    className={`ed-tab ${t.path === active ? "active" : ""} ${t.path === dragging ? "dragging" : ""}`}
                    onMouseDown={(e) => {
                      if (e.button === 1) { e.preventDefault(); closeTab(t.path); }
                      else startTabDrag(e, t.path);
                    }}>
                    <button role="tab" aria-selected={t.path === active} className="ed-tab-name" onClick={() => setActive(t.path)}>
                      <FileIcon name={name} size={14} />
                      <span>{name}</span>
                      {(twins.get(name) ?? 0) > 1 && dir && <span className="ed-tab-dir">{dir}</span>}
                    </button>
                    <button className={`ed-tab-close ${unsaved(t) ? "dirty" : ""}`} onClick={() => closeTab(t.path)}
                      aria-label={unsaved(t) ? `Close ${name}, which has unsaved changes` : `Close ${name}`}
                      title={unsaved(t) ? "Not saved yet. Press Ctrl+S to save." : "Close"}>
                      <span className="ed-dot" aria-hidden /><IClose size={13} />
                    </button>
                  </div>
                );
              })}
            </div>
            {tabBar.width > 0 && <div className="ed-tabbar-thumb" style={{ left: tabBar.left, width: tabBar.width }} onMouseDown={dragTabBar} aria-hidden />}
            </div>
          )}

          {current?.outside && (
            <div className="ed-bar">
              {current.outside === "gone"
                ? <span>This file was deleted or moved outside the editor.{unsaved(current) ? " Save to put it back with your changes." : ""}</span>
                : <span>This file was changed outside the editor, maybe by the AI.</span>}
              <span className="ed-bar-actions">
                {current.outside === "changed" && <button className="btn small" onClick={() => load(current.path)}>Load the new version</button>}
                {current.outside === "changed"
                  ? <button className="btn small ghost" onClick={() => editorApi.version(current.path).then((v) => patch(current.path, { outside: undefined, kept: v }))}>Keep mine</button>
                  : <button className="btn small ghost" onClick={() => closeTab(current.path, !unsaved(current))}>Close it</button>}
              </span>
            </div>
          )}

          <div className="ed-pane">
            {!current && <div className="ed-blank">{tree && !fatal ? "Choose a file on the left to see its code." : ""}</div>}
            {tabs.map((t) => t.view?.kind === "text" && (
              <CodeArea key={t.path} path={t.path} text={t.text} visible={t.path === active && !t.reading}
                onChange={(text) => patch(t.path, { text })}
                onCursor={(line, column) => setCursor({ line, column })}
                query={t.path === active && find ? find.query : ""} current={find?.at ?? 0}
                onMatches={onMatches} handle={code}
                reveal={hitReveal?.path === t.path ? hitReveal : undefined} onReveal={() => setHitReveal(null)} />
            ))}
            {tabs.map((t) => t.view?.kind === "text" && t.reading && (
              <MarkdownView key={"read:" + t.path} path={t.path} text={t.text} visible={t.path === active}
                isFile={(p) => files.has(p)} onOpen={openFile} onError={(m) => toast(m)} />
            ))}
            {current && !current.view && !current.error && <div className="ed-blank" />}
            {current?.error && <div className="ed-message"><p>{current.error}</p></div>}
            {current?.view?.kind === "picture" && (
              <div className="ed-picture"><img src={current.view.picture} alt={nameOf(current.path)} /></div>
            )}
            {(current?.view?.kind === "binary" || current?.view?.kind === "large") && (
              <div className="ed-message">
                <FileIcon name={nameOf(current.path)} size={40} />
                <p>{current.view.kind === "large"
                  ? `This file is too big to show here (${size(current.view.size)}).`
                  : "This file isn't text, so it can't be shown here."}</p>
                <button className="btn small" onClick={() => reveal(current.path)}>{showIn}</button>
              </div>
            )}
            {find && textOpen && (
              <div className="find-bar ed-find" role="search">
                <ISearch size={15} />
                <input ref={findBox} value={find.query} placeholder="Find in this file" aria-label="Find in this file" spellCheck={false} autoFocus
                  onChange={(e) => setFind({ query: e.target.value, at: 0 })}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") { e.preventDefault(); setFind({ ...find, at: find.at + (e.shiftKey ? -1 : 1) }); }
                    if (e.key === "Escape") { e.preventDefault(); closeFind(true); }
                  }} />
                <span className="find-count" aria-live="polite">
                  {find.query ? (matches ? `${((find.at % matches) + matches) % matches + 1} of ${matches}` : "No matches") : ""}
                </span>
                <button className="icon-btn" disabled={!matches} onClick={() => setFind({ ...find, at: find.at - 1 })} aria-label="Previous match"><IChevron size={16} className="up" /></button>
                <button className="icon-btn" disabled={!matches} onClick={() => setFind({ ...find, at: find.at + 1 })} aria-label="Next match"><IChevron size={16} /></button>
                <button className="icon-btn" onClick={() => closeFind(false)} aria-label="Close find"><IClose size={16} /></button>
              </div>
            )}
          </div>

          {current && (
            <div className="ed-status">
              <span className="ed-path">{current.path.split("/").join(" › ")}</span>
              {current.view?.kind === "text" && isMarkdown(current.path) && (
                <span className="ed-modes" role="group" aria-label="Show this file as">
                  <button className={reading ? "on" : ""} aria-pressed={reading} onClick={() => setReading(current.path, true)}
                    title="Show the finished page (Ctrl+E)">Reading</button>
                  <button className={!reading ? "on" : ""} aria-pressed={!reading} onClick={() => setReading(current.path, false)}
                    title="Show and change the text (Ctrl+E)">Editing</button>
                </span>
              )}
              {reading && <span className={unsaved(current) ? "ed-unsaved" : ""}>{unsaved(current) ? "Not saved" : "Saved"}</span>}
              {textOpen && <>
                <span>Line {cursor.line}, Column {cursor.column}</span>
                <span>{languageName(current.path)}</span>
                <span className={unsaved(current) ? "ed-unsaved" : ""}>{unsaved(current) ? "Not saved" : "Saved"}</span>
              </>}
            </div>
          )}
        </main>
      </div>

      {menu && (
        <Menu anchor={null} at={{ x: menu.x, y: menu.y }} onClose={() => setMenu(null)} width={220}>
          {!menu.node.dir && <button onClick={() => { editorApi.openExternal(menu.node.path).catch((e) => toast(errText(e))); setMenu(null); }}>Open</button>}
          <button onClick={() => { setMenu(null); startNew(false, menu.node.dir ? menu.node.path : folderOf(menu.node.path)); }}>New file…</button>
          <button onClick={() => { setMenu(null); startNew(true, menu.node.dir ? menu.node.path : folderOf(menu.node.path)); }}>New folder…</button>
          <div className="sep" />
          <button onClick={() => { reveal(menu.node.path); setMenu(null); }}>{showIn}</button>
          <div className="sep" />
          <button onClick={() => {
            navigator.clipboard.writeText(menu.node.path).then(() => toast("Copied the path.", "info"), () => toast("The path couldn't be copied."));
            setMenu(null);
          }}>Copy path</button>
        </Menu>
      )}

      {ask && (
        <div className="modal-backdrop" onMouseDown={() => setAsk(null)} onKeyDown={(e) => { if (e.key === "Escape") setAsk(null); }}>
          <div className="modal code-dialog" role="dialog" aria-modal="true" onMouseDown={(e) => e.stopPropagation()}>
            {ask.kind === "tab" && <>
              <h3>Save changes to {asked}?</h3>
              <p>If you don't save, your changes to this file will be lost.</p>
              <div className="modal-actions">
                <button className="btn ghost" onClick={() => setAsk(null)}>Cancel</button>
                <button className="btn" onClick={() => { setAsk(null); closeTab(ask.path, true); }}>Don't save</button>
                <button className="btn primary" autoFocus onClick={async () => { setAsk(null); if (await save(ask.path)) closeTab(ask.path, true); }}>Save</button>
              </div>
            </>}
            {ask.kind === "conflict" && <>
              <h3>{asked} changed since you opened it</h3>
              <p>Something else changed this file, maybe the AI or another program. You can replace those changes with yours, or load the changed file and lose your edits.</p>
              <div className="modal-actions">
                <button className="btn ghost" onClick={() => setAsk(null)}>Cancel</button>
                <button className="btn" onClick={() => { setAsk(null); load(ask.path); }}>Load the changed file</button>
                <button className="btn primary" autoFocus onClick={() => { setAsk(null); save(ask.path, true); }}>Save mine anyway</button>
              </div>
            </>}
            {ask.kind === "quit" && <>
              <h3>Save your changes before closing?</h3>
              <p>{(() => {
                const names = tabs.filter(unsaved).map((t) => nameOf(t.path));
                return names.length === 1 ? `${names[0]} has changes that aren't saved.` : `${names.length} files have changes that aren't saved: ${names.join(", ")}.`;
              })()}</p>
              <div className="modal-actions">
                <button className="btn ghost" onClick={() => setAsk(null)}>Cancel</button>
                <button className="btn" onClick={() => { setAsk(null); editorApi.close(); }}>Close without saving</button>
                <button className="btn primary" autoFocus onClick={saveAllAndClose}>Save and close</button>
              </div>
            </>}
          </div>
        </div>
      )}

      <Toasts items={toasts} onDismiss={(id) => setToasts((t) => t.filter((x) => x.id !== id))} />
    </div>
  );
}
