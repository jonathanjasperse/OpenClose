// Everything to the right of the sidebar while chatting: one chat or several
// side by side, and in coding mode the tools, which are a browser for pages
// running on this computer, a live look at the browser and the commands the AI
// is using, and the user's own terminals. Each can be dragged to a side of
// another, or out into a window of its own.
//
// What is shown never moves in the page itself, only its position does, since
// a web page loads again when it is moved. For the same reason the tools stay
// loaded while they are hidden, and what runs in a terminal keeps running.
import {
  useCallback, useEffect, useImperativeHandle, useLayoutEffect, useMemo, useRef, useState,
  type CSSProperties, type Dispatch, type ReactNode, type Ref, type SetStateAction,
} from "react";
import { createPortal } from "react-dom";
import { api, errText } from "../lib/api";
import { draggable, onDrop, setFolderUnder, useDrag, type Drag, type DragItem } from "../lib/drag";
import {
  add, addTool, isChat, itemsOf, leafOf, move, needs, place, remove, resize, show as bringUp, sidesAt,
  type Box, type Grip, type Item, type Side, type Tile, type Tree,
} from "../lib/layout";
import type { Project, TerminalState, ToWindow, WindowKind, WindowRequest } from "../lib/types";
import { BrowserPane } from "./BrowserPane";
import { CommandsPane } from "./CommandsPane";
import { IClose, IEye, IFolder, IGlobe, IMore, IPlus, ISplit, ITerminal, IWindow } from "./Icons";
import { Menu } from "./Popover";
import { TerminalPane, type FromChat, type TerminalHandle } from "./TerminalPane";

interface Term { item: Item; name: string; project: string; first?: FromChat; saved?: TerminalState }

/** Where something was let go outside the window, in screen coordinates. */
export interface Spot { x: number; y: number }

export interface WorkspaceHandle {
  /** Runs commands from a reply in one of the user's terminals. */
  run: (from: FromChat, project: Project) => void;
  /** Shows the AI's terminal. */
  watch: () => void;
  showPage: (url: string) => void;
  /** A terminal in another window printed an address. */
  printed: (url: string) => void;
  /** Takes back a tool whose window closed. */
  takeBack: (id: string, kind: WindowKind, state: string) => void;
  /** Whether a chat fits beside another. */
  fits: (next: Item) => boolean;
}

/** One chat on screen. */
export interface ChatPlace {
  item: Item;
  title: string;
  /** The chat it shows, or null before its first message. */
  chat: string | null;
  body: ReactNode;
}

const PANEL = 0.36; // the tools' share of the width until the user drags it
const panelShare = () => Number(localStorage.getItem("panelShare")) || PANEL;
/** One chat, with the tools on its right. */
export const startLayout = (chat: Item): Tree => {
  const t = addTool({ items: [chat], active: chat }, "browser", panelShare());
  return bringUp(add(t, "ai", "browser", "middle"), "browser");
};

const at = (b: Box): CSSProperties => ({ left: b.x, top: b.y, width: b.w, height: b.h });
const HEAD = { chat: 37, tool: 41 };
const places: Record<Side, string> = { left: "Show on the left", right: "Show on the right", top: "Show above", bottom: "Show below", middle: "" };

export function Workspace({
  ref, shown, tree, setTree, chats, focus, onFocus, tools, onTools, toolChat, working, projects,
  onRan, onError, onCloseChat, onDropChat, onChatWindow, onFolder,
}: {
  ref?: Ref<WorkspaceHandle>;
  shown: boolean;
  tree: Tree; setTree: Dispatch<SetStateAction<Tree>>;
  chats: ChatPlace[];
  /** The chat the keyboard, the sidebar and the title bar are for. */
  focus: Item; onFocus: (item: Item) => void;
  /** The tools are shown. */
  tools: boolean; onTools: (on: boolean) => void;
  /** The chat the tools are for, and whether the AI is writing in it. */
  toolChat: string | null; working: boolean;
  /** The folders that chat works in. Terminals open in the first. */
  projects: Project[];
  /** Commands from this chat were run. */
  onRan: (chat: string) => void;
  onError: (m: string) => void;
  onCloseChat: (item: Item) => void;
  /** A chat from the list was let go beside a place, or on it. */
  onDropChat: (chat: string, next: Item, side: Side) => void;
  /** Gives a chat its own window. */
  onChatWindow: (chat: string, spot?: Spot) => void;
  onFolder: (chat: string, folder: string) => void;
}) {
  const box = useRef<HTMLDivElement>(null);
  const [size, setSize] = useState({ w: 0, h: 0 });
  const [sizing, setSizing] = useState<Grip | null>(null);
  const [terms, setTerms] = useState<Term[]>([]);
  const [pick, setPick] = useState<{ el: HTMLElement; near: Item } | null>(null);
  const [menu, setMenu] = useState<{ item: Item; el: HTMLElement; at?: Spot } | null>(null);
  // Addresses the terminals printed, newest first, and one to show now.
  const [printed, setPrinted] = useState<string[]>([]);
  const [show, setShow] = useState<{ url: string; n: number } | null>(null);
  // The windows the browser and the AI's terminal are in, if not here.
  const [away, setAway] = useState<Partial<Record<Item, string>>>({});
  const next = useRef(1);
  const panes = useRef(new Map<Item, TerminalHandle>());
  const lastRun = useRef<Item>(""); // the terminal that ran a command last
  const pageUrl = useRef("");
  const treeRef = useRef(tree);
  treeRef.current = tree;

  useLayoutEffect(() => {
    const el = box.current!;
    const measure = () => setSize((s) => (el.clientWidth === s.w && el.clientHeight === s.h) || !el.clientWidth ? s : { w: el.clientWidth, h: el.clientHeight });
    measure();
    const watch = new ResizeObserver(measure);
    watch.observe(el);
    return () => watch.disconnect();
  }, []);

  const keep = useCallback((i: Item) => isChat(i) || tools, [tools]);
  const all: Box = useMemo(() => ({ x: 0, y: 0, ...size }), [size]);
  const { tiles, grips } = useMemo(() => place(tree, all, keep), [tree, all, keep]);
  const several = tiles.filter((t) => isChat(t.active)).length > 1;
  const headOf = (t: Tile) => (isChat(t.active) ? (several ? HEAD.chat : 0) : HEAD.tool);
  const tileOf = (item: Item) => tiles.find((t) => t.items.includes(item));
  const toolTiles = tiles.filter((t) => !isChat(t.active));

  // ---- the tools
  const open = (project?: Project, first?: FromChat, near?: Item) => {
    const item = `term:${next.current++}`;
    const base = project?.name ?? "Terminal";
    setTerms((ts) => {
      const same = ts.filter((t) => t.name === base || t.name.startsWith(`${base} `)).length;
      return [...ts, { item, name: same ? `${base} ${same + 1}` : base, project: project?.id ?? "", first }];
    });
    setTree((t) => (near && leafOf(t, near) ? add(t, item, near, "middle") : addTool(t, item, panelShare())));
    setPick(null);
    return item;
  };
  const drop = (item: Item) => {
    setTree((t) => remove(t, item) ?? t);
    if (!itemsOf(treeRef.current).some((i) => !isChat(i) && i !== item)) onTools(false);
  };
  const close = (item: Item) => { setTerms((ts) => ts.filter((t) => t.item !== item)); drop(item); };
  // Commands run in a terminal of the project that is waiting for one: one on
  // screen, the one used last, or any other. If all are busy, as with a server
  // running, they get a new one.
  const run = async (from: FromChat, project: Project) => {
    const free = terms.filter((t) => t.project === project.id).reverse();
    const rank = (t: Term) => (leafOf(treeRef.current, t.item)?.active === t.item ? 2 : t.item === lastRun.current ? 1 : 0);
    free.sort((a, b) => rank(b) - rank(a));
    try {
      for (const t of free) {
        if (!(await panes.current.get(t.item)?.run(from))) continue;
        lastRun.current = t.item;
        setTree((tr) => bringUp(tr, t.item));
        return;
      }
      lastRun.current = open(project, from);
    } catch (e) { onError(errText(e)); }
  };
  const onAddress = useCallback((url: string) => setPrinted((p) => (p[0] === url ? p : [url, ...p.filter((x) => x !== url)].slice(0, 12))), []);
  const showPage = useCallback((url: string) => {
    if (away.browser) { api.tellWindow(away.browser, { page: url }); api.frontWindow(away.browser); return; }
    setShow({ url, n: Date.now() });
    setTree((t) => bringUp(t, "browser"));
  }, [away.browser, setTree]);
  const onPage = useCallback((url: string) => { pageUrl.current = url; }, []);

  // Turned on with everything it had in other windows: it starts afresh.
  useEffect(() => {
    if (tools && !itemsOf(treeRef.current).some((i) => !isChat(i))) open(projects[0]);
  }, [tools]); // eslint-disable-line react-hooks/exhaustive-deps

  // The browser and the AI's terminal follow the chat in other windows too.
  useEffect(() => {
    const message: ToWindow = { chatId: toolChat, working, printed };
    for (const id of Object.values(away)) if (id) api.tellWindow(id, message);
  }, [away, toolChat, working, printed]);

  /** Gives a tool its own window. */
  const popTool = async (item: Item, spot?: Spot) => {
    const req = (kind: WindowKind, title: string, state: unknown): WindowRequest =>
      ({ kind, title, chat: "", state: JSON.stringify(state), dropped: !!spot, x: Math.round(spot?.x ?? 0), y: Math.round(spot?.y ?? 0) });
    const term = terms.find((t) => t.item === item);
    try {
      if (!term) {
        const id = await api.openWindow(item === "browser" ? req("browser", "Browser", { url: pageUrl.current }) : req("commands", "AI terminal", {}));
        setAway((a) => ({ ...a, [item]: id }));
        drop(item);
        return;
      }
      const pane = panes.current.get(item);
      const saved = await pane?.leave();
      if (!saved || saved.over) {
        if (saved) pane?.stay();
        onError(saved ? "This terminal has ended, so it can't have a window. Open another with +." : "The terminal is still starting. Try again in a moment.");
        return;
      }
      try {
        await api.openWindow(req("terminal", term.name, { ...saved, name: term.name, project: term.project } satisfies TerminalState));
      } catch (e) { pane?.stay(); throw e; }
      close(item);
    } catch (e) { onError(errText(e)); }
  };

  useImperativeHandle(ref, () => ({
    run, showPage, printed: onAddress,
    watch: () => { if (away.ai) api.frontWindow(away.ai); else setTree((t) => bringUp(t, "ai")); },
    fits: (next) => fits(add(treeRef.current, "chat:new", next, "right")),
    takeBack: (id, kind, state) => {
      if (kind === "terminal") {
        const saved: TerminalState | null = state ? JSON.parse(state) : null;
        if (!saved) return;
        if (saved.over) { api.closeTerminal(saved.id); return; }
        const item = `term:${next.current++}`;
        setTerms((ts) => [...ts, { item, name: saved.name, project: saved.project, saved }]);
        setTree((t) => addTool(t, item, panelShare()));
        return;
      }
      const item = kind === "browser" ? "browser" : "ai";
      setAway((a) => (a[item] === id ? { ...a, [item]: undefined } : a));
      setTree((t) => (leafOf(t, item) ? t : addTool(t, item, panelShare())));
      const url = kind === "browser" && state ? JSON.parse(state).url : "";
      if (url) setShow({ url, n: Date.now() });
    },
  }));

  // ---- dragging
  const drag = useDrag();
  const fits = (t: Tree) => { const n = needs(t, keep); return !!n && n.w <= size.w && n.h <= size.h; };
  const target = drag && findTarget(drag);
  /** What letting go here would do. */
  function findTarget(d: Drag): { hint: string; box?: Box; folder?: string; act: () => void } | null {
    const { item, x, y } = d;
    const inside = x >= 0 && y >= 0 && x < window.innerWidth && y < window.innerHeight;
    const top = document.querySelector(".titlebar")?.getBoundingClientRect().bottom ?? 0;
    if (!inside || y < top) {
      return item.alone ? { hint: "Open in its own window", act: () => popItem(item, { x: d.screenX, y: d.screenY }) } : null;
    }
    const folder = item.kind === "chat" && document.elementFromPoint(x, y)?.closest<HTMLElement>("[data-folder]")?.dataset.folder;
    if (typeof folder === "string") return { hint: "", folder, act: () => onFolder(item.id, folder) };
    if (!shown) return null;
    const r = box.current!.getBoundingClientRect();
    const px = x - r.left, py = y - r.top;
    const over = tiles.find(({ box: b }) => px >= b.x && py >= b.y && px < b.x + b.w && py < b.y + b.h);
    if (!over) return null;
    // A chat that is on screen already moves; one from the list opens.
    const here = item.kind === "place" ? item.id : chats.find((c) => c.chat === item.id)?.item;
    const chat = !here || isChat(here);
    const same = chat === isChat(over.active);
    if (here && over.items.includes(here) && over.items.length === 1) return null;
    for (const side of sidesAt(over.box, px, py, same && !(here && (chat || over.items.includes(here))))) {
      const next = over.active;
      if (side === "middle") {
        return here
          ? { hint: "Add to these tabs", box: over.box, act: () => setTree((t) => move(t, here, next, side)) }
          : { hint: "Open here", box: over.box, act: () => onDropChat(item.id, next, side) };
      }
      const name = here ?? "chat:new";
      const after = here ? move(tree, here, next, side) : add(tree, name, next, side);
      if (!fits(after)) continue;
      return {
        hint: places[side], box: place(after, all, keep).tiles.find((t) => t.items.includes(name))?.box,
        act: () => (here ? setTree((t) => move(t, here, next, side)) : onDropChat(item.id, next, side)),
      };
    }
    return { hint: "There's no room here. Make the window larger, or drag it outside.", act: () => {} };
  }
  const popItem = (item: DragItem, spot?: Spot) => {
    if (item.kind === "chat") onChatWindow(item.id, spot);
    else if (!isChat(item.id)) popTool(item.id, spot);
    else { const c = chats.find((c) => c.item === item.id); if (c?.chat) onChatWindow(c.chat, spot); }
  };
  useLayoutEffect(() => setFolderUnder(target?.folder ?? null));
  const find = useRef(findTarget);
  find.current = findTarget;
  useEffect(() => onDrop((d) => find.current(d)?.act()), []);

  const dragGrip = (g: Grip, e: { clientX: number; clientY: number }) => {
    const r = box.current!.getBoundingClientRect();
    const to = ((g.dir === "row" ? e.clientX - r.left : e.clientY - r.top) - g.from) / g.size;
    setTree((t) => resize(t, g.path, to));
  };
  // The panel's width is kept for next time.
  const keepShare = () => {
    const t = toolTiles[0], c = tiles.find((x) => isChat(x.active));
    if (t && c && tiles.length === 2 && t.box.x > c.box.x) localStorage.setItem("panelShare", (t.box.w / size.w).toFixed(3));
  };

  const label = (item: Item) => (item === "browser" ? "Browser" : item === "ai" ? "AI terminal" : terms.find((t) => t.item === item)?.name ?? "Terminal");
  const icon = (item: Item) => (item === "browser" ? <IGlobe size={14} /> : item === "ai" ? <IEye size={14} /> : <ITerminal size={14} />);
  const tab = (t: Tile, item: Item) => {
    const on = t.active === item, term = terms.find((x) => x.item === item);
    const title = term ? `Terminal in ${term.project ? term.name : "your home folder"}` : item === "ai" ? "Watch the commands the AI runs" : undefined;
    return (
      <span key={item} className={`panel-tab ${term ? "with-close" : ""} ${on ? "on" : ""}`} {...draggable({ kind: "place", id: item, label: label(item), alone: true })}
        onContextMenu={(e) => { e.preventDefault(); setMenu({ item, el: e.currentTarget, at: { x: e.clientX, y: e.clientY } }); }}>
        <button role="tab" aria-selected={on} title={title} onClick={() => setTree((tr) => bringUp(tr, item))}>{icon(item)} <span>{label(item)}</span></button>
        {term && <button className="x" aria-label={`Close terminal ${term.name}`} title="Close this terminal and stop what runs in it" onClick={() => close(item)}><IClose size={12} /></button>}
      </span>
    );
  };
  // With the tools in several places, closing one puts its tabs with the rest.
  const closeTile = (t: Tile) => {
    const other = toolTiles.find((x) => x !== t);
    if (!other) { onTools(false); return; }
    setTree((tr) => bringUp(t.items.reduce((acc, item) => move(acc, item, other.items[0], "middle"), tr), other.active));
  };
  const edges = (b: Box) => `${b.x > 0 ? "beside" : ""} ${b.y > 0 ? "below" : ""}`;
  const body = (item: Item, inner: ReactNode) => {
    const t = shown ? tileOf(item) : undefined;
    const visible = t?.active === item;
    return (
      <div key={item} className={`tile tool ${t ? edges(t.box) : ""}`} hidden={!visible}
        style={visible ? at({ ...t!.box, y: t!.box.y + HEAD.tool, h: t!.box.h - HEAD.tool }) : undefined}>{inner}</div>
    );
  };
  const visible = (item: Item) => shown && tileOf(item)?.active === item;
  const menuTile = menu && tileOf(menu.item), menuChat = menu && chats.find((c) => c.item === menu.item);

  return (
    <div className={`work ${sizing ? `sizing ${sizing.dir}` : ""}`} ref={box} hidden={!shown}>
      {chats.map((c) => {
        const t = tileOf(c.item);
        return (
          <section key={c.item} className={`tile chat ${several && focus === c.item ? "focused" : ""} ${t ? edges(t.box) : ""}`} hidden={!t} style={t && at(t.box)}
            data-place={c.item} aria-label={several ? c.title : undefined}
            onPointerDownCapture={() => focus !== c.item && onFocus(c.item)} onFocusCapture={() => focus !== c.item && onFocus(c.item)}>
            {several && <header className="chat-head" title="Drag to move this chat, or out of the window to give it its own"
              {...draggable({ kind: "place", id: c.item, label: c.title, alone: !!c.chat })}>
              <span className="t">{c.title}</span>
              <button className="tb-btn more" aria-label="Chat options" onClick={(e) => setMenu(menu?.item === c.item ? null : { item: c.item, el: e.currentTarget })}><IMore size={15} /></button>
              <button className="tb-btn x" aria-label={`Close ${c.title} here`} title="Close here. The chat stays in the list." onClick={() => onCloseChat(c.item)}><IClose size={14} /></button>
            </header>}
            {shown && c.body}
          </section>
        );
      })}
      {toolTiles.map((t) => (
        <div key={t.items[0]} className={`panel-tabs ${edges(t.box)}`} style={at({ ...t.box, h: HEAD.tool })}>
          <div className="panel-tablist" role="tablist" aria-label="Browser and terminals"
            ref={(el) => { el?.querySelector("[aria-selected=true]")?.closest(".panel-tab")?.scrollIntoView({ block: "nearest", inline: "nearest" }); }}>
            {t.items.map((item) => tab(t, item))}
            <button className="panel-new" aria-haspopup={projects.length > 1 ? "menu" : undefined} title="Open a terminal"
              onClick={(e) => (projects.length > 1 ? setPick(pick ? null : { el: e.currentTarget, near: t.items[0] }) : open(projects[0], undefined, t.items[0]))}>
              <IPlus size={14} />{terms.length === 0 && " Terminal"}
            </button>
          </div>
          <button className="tb-btn" onClick={() => closeTile(t)} title={toolTiles.length > 1 ? "Put these tabs with the others" : "Hide this panel"}
            aria-label={toolTiles.length > 1 ? "Put these tabs with the others" : "Hide this panel"}><IClose size={15} /></button>
        </div>
      ))}
      {leafOf(tree, "browser") && body("browser", <BrowserPane active={visible("browser")} chatId={toolChat} working={working} printed={printed} show={show} onPage={onPage} />)}
      {leafOf(tree, "ai") && body("ai", <CommandsPane active={visible("ai")} chatId={toolChat} working={working} />)}
      {terms.map((t) => body(t.item, <TerminalPane active={visible(t.item)} project={t.project} first={t.first} saved={t.saved}
        ref={(pane) => { if (pane) panes.current.set(t.item, pane); else panes.current.delete(t.item); }}
        onRan={onRan} onAddress={onAddress} onShow={showPage} onError={onError} />))}
      {grips.map((g) => (
        <div key={g.path} className={`split-grip ${g.dir} ${sizing?.path === g.path ? "on" : ""}`} style={at(g.box)} role="separator" tabIndex={0}
          aria-orientation={g.dir === "row" ? "vertical" : "horizontal"} aria-label="Change how the room is divided"
          onPointerDown={(e) => { if (e.button === 0) { e.preventDefault(); e.currentTarget.setPointerCapture(e.pointerId); setSizing(g); } }}
          onPointerMove={(e) => sizing && dragGrip(sizing, e)}
          onPointerUp={() => { setSizing(null); keepShare(); }} onPointerCancel={() => setSizing(null)}
          onKeyDown={(e) => {
            const by = e.key === "ArrowLeft" || e.key === "ArrowUp" ? -24 : e.key === "ArrowRight" || e.key === "ArrowDown" ? 24 : 0;
            if (!by) return;
            e.preventDefault();
            const mid = (g.dir === "row" ? g.box.x : g.box.y) + 4;
            setTree((t) => resize(t, g.path, (mid + by - g.from) / g.size));
          }} />
      ))}
      {pick && <Menu anchor={pick.el} onClose={() => setPick(null)} width={230}>
        <div className="menu-title label">Open a terminal in</div>
        {projects.map((p) => <button key={p.id} title={p.path} onClick={() => open(p, undefined, pick.near)}><IFolder size={16} /><span className="grow">{p.name}</span></button>)}
      </Menu>}
      {menu && <Menu anchor={menu.el} at={menu.at} onClose={() => setMenu(null)} align={menu.at ? "left" : "right"}>
        <button disabled={!!menuChat && !menuChat.chat} onClick={() => { popItem({ kind: "place", id: menu.item, label: "", alone: true }); setMenu(null); }}><IWindow size={16} /> Open in its own window</button>
        {menuTile && menuTile.items.length > 1 && <button disabled={!fits(move(tree, menu.item, menu.item, "bottom"))}
          onClick={() => { setTree((t) => move(t, menu.item, menu.item, "bottom")); setMenu(null); }}><ISplit size={16} /> Show below the others</button>}
        {menuChat && <button onClick={() => { onCloseChat(menu.item); setMenu(null); }}><IClose size={16} /> Close here</button>}
      </Menu>}
      {target?.box && <div className="drop-target" style={at({ x: target.box.x + 6, y: target.box.y + 6, w: target.box.w - 12, h: target.box.h - 12 })} />}
      {drag && createPortal(<div className="drag-ghost" style={{ left: Math.min(Math.max(drag.x, 0), window.innerWidth - 285), top: Math.min(Math.max(drag.y, 0), window.innerHeight - 80) }}>
        <b>{drag.item.label}</b>{target?.hint && <span>{target.hint}</span>}
      </div>, document.body)}
    </div>
  );
}
