import { useEffect, useLayoutEffect, useRef, useState, type ClipboardEvent, type CSSProperties, type KeyboardEvent } from "react";
import { AgentStrip } from "./Agent";
import { Effort, Projects } from "./Coding";
import { kindOf } from "../lib/mode";
import { LoadOptions } from "./LoadOptions";
import { useDictation } from "./Dictation";
import { awayNote, picked, picks } from "../lib/pick";
import type { Goal, Mode, Project, Settings, LibFile, ModelInfo, QueuedMessage, RemoteModel, Skill } from "../lib/types";
import { api, errText } from "../lib/api";
import { size } from "../lib/format";
import { Tip } from "./Glow";
import { Menu } from "./Popover";
import {
  IArrowUp, IBook, ICheck, IChevron, IChip, IClock, IClose, ICloud, IGlobe, IPaperclip, IPlus, IQueue, ISheet, IStop, fileClass, fileIcon,
} from "./Icons";

export interface ComposerProps {
  chatId: string | null;
  mode: Mode;
  onMode: (m: Mode) => void;
  /** What this agent chat was left on to do. */
  goal?: Goal;
  projects: Project[];
  onAdded: (f: Project) => void;
  onRemoved: (id: string) => void;
  settings: Settings;
  onLoad: (id: string, options: Settings["modelOptions"]) => Promise<void>;
  progress?: number;
  compactions: number;
  /** The text in the box. The app owns it so switching screens keeps the draft. */
  draft: string;
  onDraft: (text: string) => void;
  pending: LibFile[];
  onRemovePending: (id: string) => void;
  onAddPending: (files: LibFile[]) => void;
  /** The skills that work here, and the IDs of those chosen for this message. */
  skills: Skill[];
  chosen: string[];
  onChoose: (ids: string[]) => void;
  /** Opens the Skills page. */
  onSkills: () => void;
  onSend: (text: string) => void;
  busy: boolean;
  onStop: () => void;
  web: boolean;
  onWeb: (v: boolean) => void;
  sheet: boolean;
  onSheet: (v: boolean) => void;
  models: ModelInfo[];
  /** Models that run elsewhere, on a server or at a service. */
  remote: RemoteModel[];
  modelId: string;
  /** Whether the chosen model can see pictures: as loaded, or as its files allow. */
  seesPictures: boolean;
  onModel: (id: string) => void;
  onManageModels: () => void;
  /** Opens Settings, where servers and services are. */
  onServices: () => void;
  usage?: { used: number; max: number };
  prefill?: { text: string; n: number };
  homeMode?: boolean;
  dragging?: boolean;
  /** Files still being read after a drop (shows "Adding…"). */
  adding?: number;
  onError: (msg: string) => void;
  /** Messages written while the AI was answering; they send one by one. */
  queue: QueuedMessage[];
  onRemoveQueued: (id: string) => void;
  /** Stops the answer being written and sends a waiting message instead. */
  onSendNow: (id: string) => void;
  /** Open the scheduler with whatever is in the box. */
  onSchedule: (text: string) => void;
}

export function Composer(p: ComposerProps) {
  const [advanced, setAdvanced] = useState(false);
  const [plusMenu, setPlusMenu] = useState<HTMLElement | null>(null);
  const [modelMenu, setModelMenu] = useState<HTMLElement | null>(null);
  const [uploading, setUploading] = useState(0);
  const ta = useRef<HTMLTextAreaElement>(null);
  const dictation = useDictation(ta, JSON.stringify([p.chatId, kindOf(p.mode), p.prefill?.n]), p.onDraft, p.onError);

  useEffect(() => {
    if (p.prefill) {
      p.onDraft(p.prefill.text);
      requestAnimationFrame(() => {
        const el = ta.current;
        if (el) { el.focus(); el.setSelectionRange(el.value.length, el.value.length); }
      });
    }
  }, [p.prefill?.n]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    const el = ta.current;
    el?.focus();
    el?.setSelectionRange(el.value.length, el.value.length); // a chat that moved keeps what was written
  }, []);

  useLayoutEffect(() => {
    const el = ta.current;
    if (!el) return;
    el.style.height = "auto";
    el.style.height = Math.min(el.scrollHeight, window.innerHeight * 0.38) + "px";
  }, [p.draft]);

  const chosen = p.skills.filter((k) => p.chosen.includes(k.id));
  const installed = picks(p.models, p.remote);
  const current = picked(installed, p.modelId);
  // While the AI is answering, sending adds the message to the queue instead.
  const hasProject = p.mode.folders.length > 0 && p.mode.folders.every((id) => p.projects.some((f) => f.id === id));
  const canSend = !dictation.busy && (p.draft.trim().length > 0 || p.pending.length > 0)
    && (!p.mode.coding || hasProject) && uploading === 0 && installed.length > 0;

  const send = () => {
    if (!canSend) return;
    p.onSend(p.draft.trim());
    p.onDraft("");
  };

  const onKey = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
      e.preventDefault();
      send();
    }
  };

  const pick = async () => {
    setPlusMenu(null);
    setUploading((n) => n + 1);
    try {
      const files = await api.pickFiles();
      if (files?.length) p.onAddPending(files);
    } catch (e) {
      p.onError(errText(e));
    } finally {
      setUploading((n) => n - 1);
    }
  };

  // Pasted screenshots / images become attachments.
  const onPaste = async (e: ClipboardEvent<HTMLTextAreaElement>) => {
    const files = Array.from(e.clipboardData.files || []);
    if (!files.length) return;
    e.preventDefault();
    for (const f of files) {
      setUploading((n) => n + 1);
      try {
        const dataUrl = await new Promise<string>((res, rej) => {
          const r = new FileReader();
          r.onload = () => res(String(r.result));
          r.onerror = () => rej(r.error);
          r.readAsDataURL(f);
        });
        const name = f.name && f.name !== "image.png" ? f.name : `Pasted image ${new Date().toLocaleTimeString().replace(/[: ]/g, "-")}.png`;
        const lf = await api.importData(name, dataUrl);
        p.onAddPending([lf]);
      } catch (err) {
        p.onError(errText(err));
      } finally {
        setUploading((n) => n - 1);
      }
    }
  };

  const pct = p.usage && p.usage.max > 0 ? Math.min(1, p.usage.used / p.usage.max) : 0;

  return (
    <div className={`composer-wrap ${p.homeMode ? "home-mode" : ""}`}>
      {p.queue.length > 0 && (
        <div className="composer-queue" aria-label="Messages waiting to send">
          {p.queue.map((q, i) => (
            <div className="queued fade-in" key={q.id}>
              <IQueue size={14} />
              <span className="qt">{q.text || `${q.attachments.length} file${q.attachments.length === 1 ? "" : "s"}`}</span>
              {q.text && q.attachments.length > 0 && <span className="qa">+{q.attachments.length} file{q.attachments.length === 1 ? "" : "s"}</span>}
              <span className="qn">{i === 0 ? "Sends next" : `In line · ${i + 1}`}</span>
              <button className="qnow" onClick={() => p.onSendNow(q.id)} title="Stop this answer and send this message now">Send now</button>
              <button className="qx" onClick={() => p.onRemoveQueued(q.id)} aria-label="Remove from queue" title="Remove"><IClose size={12} /></button>
            </div>
          ))}
        </div>
      )}
      <div className={`composer ${p.dragging ? "dragging" : ""}`}>
        {p.mode.coding && <Projects p={p} />}
        {p.mode.agent && <AgentStrip p={p} />}
        {(p.pending.length > 0 || uploading > 0 || (p.adding ?? 0) > 0 || chosen.length > 0) && (
          <div className="composer-atts">
            {chosen.map((k) => (
              <div className="composer-att" key={k.id}>
                <div className="file-chip" title={k.when}>
                  <span className="fi doc"><IBook size={17} /></span>
                  <span className="nm"><div>{k.name}</div><div>Skill</div></span>
                </div>
                <button className="x" onClick={() => p.onChoose(p.chosen.filter((id) => id !== k.id))} aria-label={`Don't use ${k.name}`}><IClose size={11} /></button>
              </div>
            ))}
            {p.pending.map((f) => (
              <div className="composer-att" key={f.id}>
                {f.kind === "image" ? (
                  <img src={f.preview || `/files/${f.id}`} alt={f.name} title={f.name} />
                ) : (
                  <div className="file-chip" title={f.name}>
                    <span className={`fi ${fileClass(f.kind)}`}>{fileIcon(f.kind, 17)}</span>
                    <span className="nm">
                      <div>{f.name}</div>
                      <div>{f.kind === "sheet" ? `Spreadsheet · ${f.rows ?? 0} rows` : size(f.size)}</div>
                    </span>
                  </div>
                )}
                <button className="x" onClick={() => p.onRemovePending(f.id)} aria-label={`Remove ${f.name}`}>
                  <IClose size={11} />
                </button>
              </div>
            ))}
            {(uploading > 0 || (p.adding ?? 0) > 0) && <div className="file-chip"><span className="spin" style={{ display: "inline-flex" }}>◌</span> Adding…</div>}
          </div>
        )}
        {!p.seesPictures && p.pending.some((f) => f.kind === "image") && (
          <div className="composer-note">
            {current?.name ?? "This model"} can't see pictures, so it will only know one was added.{" "}
            {p.models.find((m) => m.model.id === current?.id)?.model.pictureReader
              ? <>To let it see them, download its picture reader under <button onClick={p.onManageModels}>AI models</button>.</>
              : <>To ask about a picture, choose a model marked with an eye under <button onClick={p.onManageModels}>AI models</button>.</>}
          </div>
        )}
        <textarea
          ref={ta}
          rows={1}
          value={p.draft}
          placeholder={
            installed.length === 0
              ? "Download an AI model to start chatting"
              : p.busy ? "Write your next message — it sends when this answer is done"
              : p.mode.coding ? "Describe a change, ask about the code, or plan a feature"
              : p.mode.agent ? (p.mode.goal && !p.goal ? "What should it work on until it's done?" : "What should the agent do? For example: find the March invoice and email it to Stefan")
              : p.sheet ? "Describe the spreadsheet you want, or attach one to change"
              : p.web ? "Ask anything — I'll search the web" : "Ask anything"
          }
          onChange={(e) => p.onDraft(e.target.value)}
          onKeyDown={onKey}
          onPaste={onPaste}
          spellCheck
        />
        <div className="composer-row">
          {dictation.button}
          <Tip tip={<><b>Add photos & files</b>PDFs, Word, Excel, pictures and more.</>}>
            <button className="tool-btn round" onClick={(e) => setPlusMenu(plusMenu ? null : e.currentTarget)} aria-label="Add">
              <IPlus size={19} />
            </button>
          </Tip>
          <Tip tip={p.web
            ? <><b>Web search is on</b>{p.mode.coding ? "The AI can look up how a library works or what an error means. It is told to keep your code out of its searches, and you see each one in the reply. Click to turn it off."
              : "I'll search the web and cite every source I use. If you ask to see something, I can also find pictures online."}</>
            : <><b>Web search is off</b>{p.mode.coding ? "The AI works from your project and what it already knows, and looks nothing up online." : p.mode.agent ? "The agent works with what is on this computer and looks nothing up online." : "Answers come only from what the AI already knows — nothing is looked up online."} Click to turn it on.</>}>
            <button className={`tool-btn ${p.web ? "on" : ""}`} onClick={() => p.onWeb(!p.web)} aria-pressed={p.web} aria-label="Web search">
              <IGlobe size={16} /> <span className="wide">Web search</span>
            </button>
          </Tip>
          {!p.mode.coding && <Tip tip={<><b>Schedule a message</b>Send something later, or every day — like a morning news summary.</>}>
            <button className="tool-btn round" disabled={dictation.busy} onClick={() => p.onSchedule(p.draft)} aria-label="Schedule a message">
              <IClock size={17} />
            </button>
          </Tip>}
          {p.sheet && (
            <Tip tip={<><b>Spreadsheet mode</b>Replies can create or edit real Excel files. Click to turn off.</>}>
              <button className="tool-btn sheet-on" onClick={() => p.onSheet(false)}>
                <ISheet size={15} /> <span className="wide">Spreadsheet</span> <IClose size={13} />
              </button>
            </Tip>
          )}
          <div className="spacer" />
          {!p.mode.coding && p.usage && p.usage.max > 0 && pct > 0.02 && (
            <Tip align="right" tip={<><b>Conversation memory: {Math.round(pct * 100)}% used</b>When it fills up, older messages are summarized automatically so you can keep going.</>}>
              <span className="ctx-ring"><Ring pct={pct} /></span>
            </Tip>
          )}
          <div className="model-controls">
            <Effort mode={p.mode} change={p.onMode} />
            {installed.length > 0 && (
              <button className="model-btn" title={awayNote(current?.away)} onClick={(e) => setModelMenu(modelMenu ? null : e.currentTarget)}>
                {current?.away && <ICloud size={15} />}<span>{current?.name ?? "Choose model"}</span> <IChevron size={15} />
              </button>
            )}
          </div>
          {p.busy && (
            <Tip align="right" tip={<><b>Stop</b>Stop this answer. Waiting messages still send.</>}>
              <button className="send-btn stop" onClick={p.onStop} aria-label="Stop">
                <IStop size={13} />
              </button>
            </Tip>
          )}
          {(!p.busy || canSend) && (
            <Tip align="right" tip={p.busy ? <><b>Add to queue</b>Sends as soon as the current answer is finished.</> : <><b>Send</b>Press Enter. Shift+Enter for a new line.</>}>
              <button className="send-btn" onClick={send} disabled={!canSend} aria-label={p.busy ? "Add to queue" : "Send"}>
                <IArrowUp size={18} />
              </button>
            </Tip>
          )}
        </div>
      </div>
      {p.mode.coding && <div className="context-info">
        <div>
          <span>Context {p.usage?.max ? Math.round(pct * 100) + "%" : "· Auto"}</span>
          <progress className="ctx-used" aria-label="Context used" value={pct} max={1} style={{ "--used": Math.min(1, pct) } as CSSProperties} />
          <span>{p.usage?.max ? p.usage.used.toLocaleString() + " / " + p.usage.max.toLocaleString() : "Waiting for model"}</span>
        </div>
        <div>
          <span>{p.progress && p.progress < 100 ? "Compacting" : "Auto-compact"}</span>
          <progress aria-label="Compaction" value={p.progress && p.progress < 100 ? p.progress / 100 : Math.min(1, pct / 0.75)} max={1} />
          <span>{p.progress && p.progress < 100 ? p.progress + "%" : "at 75%" + (p.compactions ? " · " + p.compactions + " done" : "")}</span>
        </div>
      </div>}
      {advanced && <LoadOptions p={p} close={() => setAdvanced(false)} />}
      {!p.homeMode && !p.mode.coding && (
        <div className="composer-foot">OpenClose</div>
      )}

      {plusMenu && (
        <Menu anchor={plusMenu} onClose={() => setPlusMenu(null)} above width={270}>
          <button onClick={pick}><IPaperclip size={16} /> Add photos & files</button>
          {!p.mode.coding && !p.mode.agent && <button onClick={() => { p.onSheet(!p.sheet); setPlusMenu(null); }}>
            <ISheet size={16} /> {p.sheet ? "Stop making spreadsheets" : "Create or edit a spreadsheet"}
          </button>}
          <div className="sep" />
          <div className="menu-title label">Use a skill</div>
          {p.skills.length > 0 && <div className="menu-list">{p.skills.map((k) => {
            const on = p.chosen.includes(k.id);
            return <button key={k.id} title={k.when} aria-pressed={on} onClick={() => { p.onChoose(on ? p.chosen.filter((id) => id !== k.id) : [...p.chosen, k.id]); setPlusMenu(null); }}>
              <IBook size={16} /><span className="grow">{k.name}</span>{on && <ICheck size={16} />}
            </button>;
          })}</div>}
          <button onClick={() => { p.onSkills(); setPlusMenu(null); }}><IPlus size={16} /> {p.skills.length ? "Manage skills…" : "Make a skill…"}</button>
        </Menu>
      )}
      {modelMenu && (
        <Menu anchor={modelMenu} onClose={() => setModelMenu(null)} align="right" above width={300}>
          <div className="menu-title label">AI model</div>
          <div className="menu-list" ref={showChosen}>{installed.map((m) => (
            <button key={m.id} title={awayNote(m.away)} aria-current={m.id === current?.id} onClick={() => { p.onModel(m.id); setModelMenu(null); }}>
              <span style={{ flex: 1, minWidth: 0 }}>
                <div>{m.name}</div>
                <div className="muted model-note">{m.away && <ICloud size={13} />}{m.note}</div>
              </span>
              {m.id === current?.id && <ICheck size={16} />}
            </button>
          ))}</div>
          <div className="sep" />
          {!current?.away && <button onClick={() => { setAdvanced(true); setModelMenu(null); }}><IChip size={16} /> Advanced model settings…</button>}
          <button onClick={() => { p.onManageModels(); setModelMenu(null); }}><IChip size={16} /> Get more models…</button>
          {p.settings.remoteModels && <button onClick={() => { p.onServices(); setModelMenu(null); }}><ICloud size={16} /> Servers and services…</button>}
        </Menu>
      )}
    </div>
  );
}

/** Scrolls a long list to the model in use, once the menu has its size. */
function showChosen(list: HTMLDivElement | null) {
  requestAnimationFrame(() => list?.querySelector('[aria-current="true"]')?.scrollIntoView({ block: "nearest" }));
}

function Ring({ pct }: { pct: number }) {
  const r = 8, c = 2 * Math.PI * r;
  const color = pct > 0.85 ? "var(--amber)" : "var(--accent)";
  return (
    <svg width="20" height="20" viewBox="0 0 20 20">
      <circle cx="10" cy="10" r={r} fill="none" stroke="var(--surface-3)" strokeWidth="2.5" />
      <circle cx="10" cy="10" r={r} fill="none" stroke={color} strokeWidth="2.5" strokeLinecap="round"
        strokeDasharray={`${c * pct} ${c}`} transform="rotate(-90 10 10)" />
    </svg>
  );
}
