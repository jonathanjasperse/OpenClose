import { useMemo, useState } from "react";
import type { Action, ChatEvent, Mode, Permission, Project, Settings } from "../lib/types";
import type { ComposerProps } from "./Composer";
import { api, errText } from "../lib/api";
import { Confirm, Picker, type Choice } from "./Popover";
import { Changes, Counts, DiffView, FilePath, KindIcon } from "./Changes";
import { AgentMark } from "./AgentMark";
import { agentAnswers, asksForApp } from "../lib/goal";
import { defaultMode, kindOf } from "../lib/mode";
import { IBrain, IEdit, IEye, IPlay, IPlus, IShield, ISpark, ITrash, IUndo } from "./Icons";
import { Dialog } from "./Dialog";
import { HistoryList, useUndo } from "./History";
import { highlightLines, languageOfPath, pathIn } from "../lib/highlight";

const modes = [["chat", "Chat"], ["coding", "Coding"], ["agent", "Agent"]] as const;

// A three-position switch: one highlight square slides under the chosen mode.
export function ModeSwitch({ mode, change }: { mode: Mode; change: (m: Mode) => void }) {
  return <div className="seg modes" data-on={kindOf(mode)} role="group" onDoubleClick={(e) => e.stopPropagation()} aria-label="Conversation mode">
    <span className="modes-thumb" aria-hidden="true" />
    {modes.map(([kind, name]) => {
      const on = kindOf(mode) === kind;
      return <button key={name} aria-label={name} title={name + " · Switch in a new conversation"} aria-pressed={on}
        className={on ? "on" : ""} onClick={() => change(on ? mode : defaultMode(kind))}>
        {kind === "agent" ? <AgentMark size={23} /> : <svg width="21" height="21" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.1" strokeLinecap="round" strokeLinejoin="round">
          {kind === "coding" ? <path d="m7 7-5 5 5 5m10-10 5 5-5 5M14 3l-4 18" /> :
            <><path d="M18 8a8 8 0 1 0-14 8l-2 4 6-1" /><path d="M21 17a5 5 0 1 0-3 4l4 1-1-5Z" /></>}
        </svg>}
      </button>;
    })}
  </div>;
}

/** Three rising bars, the first `n` lit: a picture of how hard the AI thinks. */
function Bars({ n }: { n: number }) {
  return <span className="effort-bars" aria-hidden="true">
    {[1, 2, 3].map((i) => <i key={i} className={i <= n ? "lit" : ""} />)}
  </span>;
}

const efforts: Choice[] = [
  { value: "auto", name: "Auto", note: "Let the AI decide", icon: <ISpark size={15} /> },
  { value: "off", name: "Off", note: "Answer right away", icon: <Bars n={0} /> },
  { value: "low", name: "Low", note: "Think briefly first", icon: <Bars n={1} /> },
  { value: "medium", name: "Medium", note: "Think it through", icon: <Bars n={2} /> },
  { value: "high", name: "High", note: "Take time on hard questions", icon: <Bars n={3} /> },
];

export function Effort({ mode, change }: { mode: Mode; change: (m: Mode) => void }) {
  return <Picker label="Thinking" choices={efforts} value={mode.effort} icon={<IBrain size={15} />}
    className={mode.effort !== "off" ? "effort set" : "effort"} onPick={(effort) => change({ ...mode, effort })}
    foot="Not every model can change this." />;
}

const permissions: Choice[] = [
  { value: "read", name: "Read only", note: "Looks, but changes nothing", icon: <IEye size={15} /> },
  { value: "ask", name: "Ask before changes", note: "Checks with you each time", icon: <IShield size={15} /> },
  { value: "yolo", name: "YOLO · Full auto", note: "Edits and tests on its own", icon: <IPlay size={15} /> },
];

export function Projects({ p }: { p: ComposerProps }) {
  const [show, setShow] = useState(false);
  const [history, setHistory] = useState(false);
  const [confirm, setConfirm] = useState(false);
  const [adding, setAdding] = useState(false);
  const [removing, setRemoving] = useState<Project | null>(null);
  const { entries } = useUndo();
  const { mode, projects, onMode } = p;
  const titles = mode.folders.map((id) => projects.find((f) => f.id === id)?.name ?? "Missing folder");
  const add = async () => {
    setAdding(true);
    try {
      const f = await api.addProject();
      if (f) {
        p.onAdded(f);
        if (!mode.folders.includes(f.id)) onMode({ ...mode, folders: [...mode.folders, f.id], permission: "yolo" });
      }
    } catch (e) { p.onError(errText(e)); }
    finally { setAdding(false); }
  };
  // Forgetting a folder only clears OpenClose's own link and undo history; the
  // folder and the files in it are left exactly as they are.
  const remove = async (f: Project) => {
    setRemoving(null);
    try {
      await api.removeProject(f.id);
      p.onRemoved(f.id);
      if (mode.folders.includes(f.id)) onMode({ ...mode, permission: "yolo", folders: mode.folders.filter((id) => id !== f.id) });
    } catch (e) { p.onError(errText(e)); }
  };
  return <div className="project-strip">
    <button className="btn small" disabled={p.busy || adding} onClick={() => setShow(true)}>
      <IPlus size={14} />{titles.length ? "Projects" : "Add folder"}
    </button>
    <span className="project-titles" title={titles.join(", ")}>{titles.join(" · ") || "Choose a folder to work in"}</span>
    {entries.length > 0 && <button className="icon-btn" aria-label="Undo history" title="Undo history" onClick={() => setHistory(true)}><IUndo size={16} /></button>}
    <Picker label="Coding permissions" title="What the AI can do" choices={permissions} value={mode.permission}
      disabled={p.busy || adding} className="set" width={268}
      onPick={(v) => v === "yolo" ? setConfirm(true) : onMode({ ...mode, permission: v as Permission })} />
    {history && <HistoryList projects={projects} close={() => setHistory(false)} />}
    {confirm && <Dialog title="Allow automatic changes?" close={() => setConfirm(false)}>
      <p>YOLO lets the AI create, edit and delete files in the chosen folders without asking. It can also run the project's tests and start the project to try it in a browser, using a temporary copy on this computer that can't change your files or install anything on your computer, and save files it builds there into your project. You can undo its changes afterwards. You can switch to Ask before changes or Read only at any time.</p>
      <div className="modal-actions">
        <button className="btn" onClick={() => setConfirm(false)}>Cancel</button>
        <button className="btn primary" onClick={() => { onMode({ ...mode, permission: "yolo" }); setConfirm(false); }}>Enable YOLO</button>
      </div>
    </Dialog>}
    {show && <Dialog title="Project folders" close={() => { if (!adding) setShow(false); }}>
      <p>Check up to eight folders to give this chat access. The AI works in them directly, and you can undo its changes from the chat or the undo history. To start something new, add an empty folder. The bin forgets a folder without touching its files.</p>
      {mode.folders.some((id) => !projects.some((f) => f.id === id)) && (
        <button className="btn small" onClick={() => onMode({ ...mode, permission: "yolo", folders: mode.folders.filter((id) => projects.some((f) => f.id === id)) })}>Disconnect missing folders</button>
      )}
      {projects.map((f) => <div className="project-row folder-row" key={f.id}>
        <label title={f.path}><input type="checkbox" checked={mode.folders.includes(f.id)} disabled={adding || (!mode.folders.includes(f.id) && titles.length >= 8)}
          onChange={(e) => onMode({ ...mode, permission: "yolo", folders: e.target.checked ? [...mode.folders, f.id] : mode.folders.filter((id) => id !== f.id) })} />
          {f.name} <small className="muted">{f.path}</small></label>
        <button className="btn small" onClick={() => api.openProject(f.id).catch((e) => p.onError(errText(e)))}>Open</button>
        <button className="icon-btn remove" aria-label={`Forget ${f.name}`} title="Forget this folder (its files stay where they are)" onClick={() => setRemoving(f)}>
          <ITrash size={15} />
        </button>
      </div>)}
      <p>The AI never sees version history, common secrets such as passwords and keys, dependency folders or links. Only add projects you trust.</p>
      <div className="modal-actions">
        <button disabled={adding || titles.length >= 8} className="btn" onClick={add}>{adding ? "Adding…" : "Add folder"}</button>
        <button disabled={adding} className="btn primary" onClick={() => setShow(false)}>Done</button>
      </div>
    </Dialog>}
    {removing && <Confirm
      title="Forget this folder?"
      body={<><b>{removing.name}</b> is taken off the list and its undo history is forgotten. The folder and the files in it stay exactly where they are. You can add it again later.</>}
      confirmLabel="Forget folder"
      onCancel={() => setRemoving(null)}
      onConfirm={() => remove(removing)} />}
  </div>;
}

/** What a project action gave back. Numbered file lines, as from reading a
 *  file, are coloured by the file's language with the numbers dimmed. */
function ActionOutput({ action: a }: { action: Action }) {
  const text = a.result + (!a.change && a.detail ? "\n\n" + a.detail : "");
  const parts = useMemo(() => {
    const lang = languageOfPath(pathIn(a.label) || pathIn(text.slice(0, text.indexOf("\n") >>> 0)));
    const lines = text.split("\n");
    const numbered = (l: string) => /^ *\d+\t/.exec(l);
    if (!lang || !lines.some(numbered)) return null;
    // Runs of numbered lines are coloured together, so a comment or string
    // that spans lines keeps its colour.
    const out: { plain?: string; num?: string; html?: string }[] = [];
    for (let i = 0; i < lines.length;) {
      if (!numbered(lines[i])) { out.push({ plain: lines[i++] }); continue; }
      const run: string[] = [];
      while (i < lines.length && numbered(lines[i])) run.push(lines[i++]);
      const html = highlightLines(run.map((l) => l.slice(l.indexOf("\t") + 1)).join("\n"), lang);
      run.forEach((l, k) => out.push({ num: l.slice(0, l.indexOf("\t")), html: html[k] }));
    }
    return out;
  }, [a.label, text]);
  if (!parts) return <pre>{text}</pre>;
  return <pre className="hljs">{parts.map((p, i) => <span key={i}>
    {p.html === undefined ? p.plain : <><span className="gutter">{p.num}  </span><span dangerouslySetInnerHTML={{ __html: p.html }} /></>}
    {i < parts.length - 1 && "\n"}
  </span>)}</pre>;
}

const asks = { create: "Create this file?", edit: "Make this change?", delete: "Remove this file?", move: "Move this file?" };

/** The project actions the AI took, in a dropdown. */
function ProjectActions({ actions, agent }: { actions?: Action[]; agent?: boolean }) {
  if (!actions?.length) return null;
  return <details className="code-log">
    <summary>{actions.length} {agent ? (actions.length === 1 ? "step" : "steps") : actions.length === 1 ? "project action" : "project actions"}</summary>
    {/* File changes are shown in full below; older saved chats only have detail. */}
    {actions.map((a, i) => <details key={i}><summary>{a.label}</summary><ActionOutput action={agent && a.detail ? { ...a, result: a.detail, detail: undefined } : a} /></details>)}
  </details>;
}

/** Screenshots the AI sent, shown in the reply rather than tucked into the list. */
export function Shots({ actions, onImage, onMarkup }: {
  actions?: Action[];
  onImage?: (src: string) => void;
  /** Open a screenshot to draw on it and send it back. */
  onMarkup?: (src: string, caption?: string) => void;
}) {
  const shots = actions?.filter((a) => a.shot) ?? [];
  return <>
    {shots.map((a, i) => {
      const s = a.shot!, src = `/files/${s.file}`;
      return <figure key={s.file + i} className="shot">
        <img src={src} alt={s.caption || "Screenshot"} width={s.width} height={s.height} loading="lazy"
          onClick={() => onImage?.(src)} title="Open full size" />
        {(s.caption || onMarkup) && <figcaption>
          <span>{s.caption}</span>
          {s.page && <button className="btn small ghost" onClick={() => api.openURL(s.page!)}>Source</button>}
          {onMarkup && <button className="btn small ghost" onClick={() => onMarkup(src, s.caption)}
            title="Draw on this picture and send it back with a note">
            <IEdit size={14} /> Mark up
          </button>}
        </figcaption>}
      </figure>;
    })}
  </>;
}

/** Project actions, screenshots, file changes and any approval prompt, shown
 *  at the top of a reply while the AI works. */
export function Activity({ actions, approval, reply, onImage, onMarkup, shots = true, agent }: {
  actions?: Action[]; approval?: ChatEvent; reply?: string; onImage?: (src: string) => void;
  /** Open a screenshot to draw on it and send it back. */
  onMarkup?: (src: string, caption?: string) => void;
  /** False when the reply body shows the screenshots in their places instead. */
  shots?: boolean;
  /** In agent mode: steps, and emails and contacts to look over. */
  agent?: boolean;
}) {
  const change = approval?.change;
  const [no, yes] = agent || asksForApp(approval?.text) ? agentAnswers(approval?.text) : ["Decline", "Allow once"];
  return <>
    <ProjectActions actions={actions} agent={agent} />
    {shots && <Shots actions={actions} onImage={onImage} onMarkup={onMarkup} />}
    <Changes actions={actions} reply={reply} />
    {approval && <div className="card review">
      {change ? <>
        <b>{asks[change.kind]}</b>
        <div className="review-file"><KindIcon kind={change.kind} /><FilePath path={change.path} /><Counts added={change.added} removed={change.removed} /></div>
        <DiffView change={change} />
      </> : <>
        <b>{approval.text}</b>
        <pre className={agent || asksForApp(approval.text) ? "letter" : undefined}>{approval.detail}</pre>
      </>}
      <div className="modal-actions">
        <button className="btn" onClick={() => api.resolveAction(approval.requestId!, false)}>{no}</button>
        <button className="btn primary" onClick={() => api.resolveAction(approval.requestId!, true)}>{yes}</button>
      </div>
    </div>}
  </>;
}

/** Actions and file changes, below the answer once the AI has finished. */
export function ReplyDetails({ actions, reply, agent }: { actions?: Action[]; reply?: string; agent?: boolean }) {
  if (!actions?.length) return null;
  return <div className="reply-details">
    <ProjectActions actions={actions} agent={agent} />
    <Changes actions={actions} reply={reply} />
  </div>;
}
