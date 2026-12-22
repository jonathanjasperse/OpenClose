// The panel on the right in coding mode: a browser for pages running on this
// computer, a live look at the browser and the commands the AI is using, and
// the user's own terminals. It stays loaded while it is hidden, so what runs
// in a terminal keeps running and a page keeps its place.
import { useCallback, useEffect, useRef, useState } from "react";
import type { Project } from "../lib/types";
import { errText } from "../lib/api";
import { IClose, IEye, IFolder, IGlobe, IPlus, ITerminal } from "./Icons";
import { Menu } from "./Popover";
import { BrowserPane } from "./BrowserPane";
import { CommandsPane } from "./CommandsPane";
import { TerminalPane, type FromChat, type TerminalHandle } from "./TerminalPane";

interface Term { key: number; name: string; project: string; first?: FromChat }

/** What the chat asks of the panel, with a number of its own each time: to run
 *  commands the user clicked Run on, or to show the AI's terminal. */
export type PanelRequest = { n: number } & ({ commands: string[]; project: Project; chat: string } | { watch: true });

let handled = 0; // the last request, so none runs twice, even in a new panel
const MIN = 300, ROOM = 360; // the narrowest panel, and what the chat keeps
const clamp = (w: number, sidebar: number) => Math.max(MIN, Math.min(w, window.innerWidth - sidebar - ROOM));

export function SidePanel({ shown, sidebar, chatId, working, projects, request, onRan, onClose, onError }: {
  shown: boolean; sidebar: number; chatId: string | null;
  /** The AI is writing a reply in this chat, so its browser may be open. */
  working: boolean;
  /** The folders this chat works in. Terminals open in the first. */
  projects: Project[];
  request: PanelRequest | null;
  /** Commands from this chat were run. */
  onRan: (chat: string) => void;
  onClose: () => void; onError: (m: string) => void;
}) {
  const [width, setWidth] = useState(() => Number(localStorage.getItem("panelWidth")) || Math.round(window.innerWidth * 0.36));
  const [, redraw] = useState(0);
  const [dragging, setDragging] = useState(false);
  const [tab, setTab] = useState<"browser" | "ai" | number>("browser");
  const [terms, setTerms] = useState<Term[]>([]);
  const [pick, setPick] = useState<HTMLElement | null>(null);
  // Addresses the terminals printed, newest first, and one to show now.
  const [printed, setPrinted] = useState<string[]>([]);
  const [show, setShow] = useState<{ url: string; n: number } | null>(null);
  const next = useRef(1);
  const strip = useRef<HTMLDivElement>(null);
  const panes = useRef(new Map<number, TerminalHandle>());
  const lastRun = useRef(0); // the terminal that ran a command last

  useEffect(() => {
    const fit = () => redraw((n) => n + 1); // the width is clamped again
    window.addEventListener("resize", fit);
    return () => window.removeEventListener("resize", fit);
  }, []);

  // With several terminals open, the tab in front may be out of sight.
  useEffect(() => {
    strip.current?.querySelector("[aria-selected=true]")?.closest(".panel-tab")?.scrollIntoView({ block: "nearest", inline: "nearest" });
  }, [tab, shown]);

  const open = (project?: Project, first?: FromChat) => {
    const key = next.current++;
    const base = project?.name ?? "Terminal";
    setTerms((ts) => {
      const same = ts.filter((t) => t.name === base || t.name.startsWith(`${base} `)).length;
      return [...ts, { key, name: same ? `${base} ${same + 1}` : base, project: project?.id ?? "", first }];
    });
    setTab(key);
    setPick(null);
    return key;
  };
  // Commands run in a terminal of the project that is waiting for one: the
  // one on screen, the one used last, or any other. If all are busy, as with
  // a server running, they get a new one.
  const run = async (from: FromChat, project: Project) => {
    const free = terms.filter((t) => t.project === project.id).reverse();
    const rank = (t: Term) => (t.key === tab ? 2 : t.key === lastRun.current ? 1 : 0);
    free.sort((a, b) => rank(b) - rank(a));
    try {
      for (const t of free) {
        if (!(await panes.current.get(t.key)?.run(from))) continue;
        lastRun.current = t.key;
        setTab(t.key);
        return;
      }
      lastRun.current = open(project, from);
    } catch (e) { onError(errText(e)); }
  };
  useEffect(() => {
    if (!request || request.n === handled) return;
    handled = request.n;
    if ("watch" in request) setTab("ai");
    else run(request, request.project);
  }, [request]); // eslint-disable-line react-hooks/exhaustive-deps
  const close = (key: number) => {
    const i = terms.findIndex((t) => t.key === key);
    const left = terms.filter((t) => t.key !== key);
    setTerms(left);
    if (tab === key) setTab(left[Math.min(i, left.length - 1)]?.key ?? "browser");
  };
  const onAddress = useCallback((url: string) => setPrinted((p) => (p[0] === url ? p : [url, ...p.filter((x) => x !== url)].slice(0, 12))), []);
  const showPage = useCallback((url: string) => { setShow({ url, n: Date.now() }); setTab("browser"); }, []);

  const drag = (e: React.PointerEvent<HTMLDivElement>) => {
    if (e.button !== 0) return;
    e.preventDefault();
    e.currentTarget.setPointerCapture(e.pointerId);
    setDragging(true);
  };
  const w = clamp(width, sidebar);
  return (
    <aside className={`panel ${dragging ? "dragging" : ""}`} hidden={!shown} style={{ width: w }} aria-label="Browser and terminal">
      <div className="panel-grip" role="separator" aria-orientation="vertical" aria-label="Resize the panel" tabIndex={0}
        onPointerDown={drag}
        onPointerMove={(e) => dragging && setWidth(clamp(window.innerWidth - e.clientX, sidebar))}
        onPointerUp={() => { setDragging(false); localStorage.setItem("panelWidth", String(w)); }}
        onPointerCancel={() => setDragging(false)}
        onKeyDown={(e) => {
          const by = e.key === "ArrowLeft" ? 24 : e.key === "ArrowRight" ? -24 : 0;
          if (by) { e.preventDefault(); const to = clamp(w + by, sidebar); setWidth(to); localStorage.setItem("panelWidth", String(to)); }
        }} />
      <div className="panel-tabs">
        <div className="panel-tablist" ref={strip} role="tablist" aria-label="Browser and terminals">
          <button role="tab" aria-selected={tab === "browser"} className="panel-tab" onClick={() => setTab("browser")}><IGlobe size={14} /> Browser</button>
          <button role="tab" aria-selected={tab === "ai"} className="panel-tab" onClick={() => setTab("ai")} title="Watch the commands the AI runs"><IEye size={14} /> AI terminal</button>
          {terms.map((t) => (
            <span key={t.key} className={`panel-tab with-close ${tab === t.key ? "on" : ""}`}>
              <button role="tab" aria-selected={tab === t.key} onClick={() => setTab(t.key)} title={`Terminal in ${t.project ? t.name : "your home folder"}`}><ITerminal size={14} /> <span>{t.name}</span></button>
              <button className="x" aria-label={`Close terminal ${t.name}`} title="Close this terminal and stop what runs in it" onClick={() => close(t.key)}><IClose size={12} /></button>
            </span>
          ))}
          <button className="panel-new" aria-haspopup={projects.length > 1 ? "menu" : undefined} title="Open a terminal"
            onClick={(e) => (projects.length > 1 ? setPick(pick ? null : e.currentTarget) : open(projects[0]))}>
            <IPlus size={14} />{terms.length === 0 && " Terminal"}
          </button>
        </div>
        <button className="tb-btn" onClick={onClose} title="Hide this panel" aria-label="Hide this panel"><IClose size={15} /></button>
      </div>
      {pick && <Menu anchor={pick} onClose={() => setPick(null)} width={230}>
        <div className="menu-title label">Open a terminal in</div>
        {projects.map((p) => <button key={p.id} title={p.path} onClick={() => open(p)}><IFolder size={16} /><span className="grow">{p.name}</span></button>)}
      </Menu>}
      <div className="panel-body">
        <BrowserPane active={shown && tab === "browser"} chatId={chatId} working={working} printed={printed} show={show} onError={onError} />
        <CommandsPane active={shown && tab === "ai"} chatId={chatId} working={working} />
        {terms.map((t) => <TerminalPane key={t.key} active={shown && tab === t.key} project={t.project} first={t.first}
          ref={(pane) => { if (pane) panes.current.set(t.key, pane); else panes.current.delete(t.key); }}
          onRan={onRan} onAddress={onAddress} onShow={showPage} onError={onError} />)}
      </div>
    </aside>
  );
}
