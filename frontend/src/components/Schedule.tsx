import { useEffect, useMemo, useState } from "react";
import { createPortal } from "react-dom";
import type { Repeat, ScheduledTask } from "../lib/types";
import { api, errText } from "../lib/api";
import { when } from "../lib/format";
import { GlowCard, Toggle } from "./Glow";
import { ICalendar, IClock, IEdit, IExternal, IGlobe, IPlay, IPlus, ISheet, ITrash, IWarn } from "./Icons";
import { Confirm } from "./Popover";

const REPEATS: [Repeat, string][] = [["once", "Once"], ["daily", "Every day"], ["weekdays", "Weekdays"], ["weekly", "Every week"]];

/** "Tomorrow at 8:00 AM", "Tue, Dec 2 at 8:00 AM" … */
export function friendlyTime(d: Date): string {
  const now = new Date();
  const time = d.toLocaleTimeString([], { hour: "numeric", minute: "2-digit" });
  const tomorrow = new Date(now); tomorrow.setDate(now.getDate() + 1);
  if (d.toDateString() === now.toDateString()) return `Today at ${time}`;
  if (d.toDateString() === tomorrow.toDateString()) return `Tomorrow at ${time}`;
  const sameYear = d.getFullYear() === now.getFullYear();
  return `${d.toLocaleDateString([], { weekday: "short", month: "short", day: "numeric", year: sameYear ? undefined : "numeric" })} at ${time}`;
}

export function repeatLabel(r: Repeat, d: Date): string {
  const time = d.toLocaleTimeString([], { hour: "numeric", minute: "2-digit" });
  switch (r) {
    case "daily": return `Every day at ${time}`;
    case "weekdays": return `Weekdays at ${time}`;
    case "weekly": return `Every ${d.toLocaleDateString([], { weekday: "long" })} at ${time}`;
    default: return "Once";
  }
}

const at = (days: number, hour: number, minute = 0) => {
  const d = new Date();
  d.setDate(d.getDate() + days);
  d.setHours(hour, minute, 0, 0);
  return d;
};

/** Quick choices people actually use; each returns a time in the future. */
function quickTimes(): { label: string; date: Date }[] {
  const now = new Date();
  const inHour = new Date(now.getTime() + 60 * 60 * 1000);
  inHour.setMinutes(Math.ceil(inHour.getMinutes() / 5) * 5, 0, 0);
  const evening = now.getHours() < 18 ? at(0, 18) : at(1, 18);
  const daysToMonday = ((8 - now.getDay()) % 7) || 7;
  return [
    { label: "In 1 hour", date: inHour },
    { label: now.getHours() < 18 ? "This evening" : "Tomorrow evening", date: evening },
    { label: "Tomorrow morning", date: at(1, 8) },
    { label: "Monday morning", date: at(daysToMonday, 8) },
  ];
}

// <input type="datetime-local"> wants local time without a zone.
const toLocalInput = (d: Date) => {
  const p = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`;
};

export interface EditorInit {
  task?: ScheduledTask;          // editing an existing one
  prompt?: string;               // new: prefilled from the message box
  chatId?: string | null;        // the chat that's open, if any
  chatTitle?: string;
  web?: boolean;
  sheet?: boolean;
  modelId?: string;
}

/** Dialog to send a message later, or on a repeating schedule. */
export function ScheduleEditor({ init, onClose, onSaved }: {
  init: EditorInit; onClose: () => void; onSaved: (t: ScheduledTask) => void;
}) {
  const t = init.task;
  const quick = useMemo(quickTimes, []);
  const [prompt, setPrompt] = useState(t?.prompt ?? init.prompt ?? "");
  const [date, setDate] = useState<Date>(t ? new Date(t.next) : quick[2].date);
  const [repeat, setRepeat] = useState<Repeat>(t?.repeat ?? "once");
  const [inChat, setInChat] = useState(t ? !!t.chatId : !!init.chatId);
  const [web, setWeb] = useState(t?.webSearch ?? init.web ?? false);
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);
  const chatId = t?.chatId ?? init.chatId ?? "";

  useEffect(() => {
    const key = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  }, [onClose]);

  const save = async () => {
    setError("");
    if (!prompt.trim()) { setError("Write the message you want to send."); return; }
    if (repeat === "once" && date.getTime() < Date.now() - 30_000) { setError("That time has already passed — pick a later one."); return; }
    setSaving(true);
    try {
      const saved = await api.saveSchedule({
        ...(t ?? {}),
        prompt: prompt.trim(),
        next: date.toISOString(),
        repeat,
        chatId: inChat && chatId ? chatId : "",
        webSearch: web,
        sheetMode: t?.sheetMode ?? init.sheet ?? false,
        modelId: t?.modelId ?? init.modelId ?? "",
        enabled: t?.enabled ?? true,
      });
      onSaved(saved);
    } catch (e) {
      setError(errText(e));
      setSaving(false);
    }
  };

  const picked = (d: Date) => Math.abs(d.getTime() - date.getTime()) < 60_000;

  return createPortal(
    <div className="modal-backdrop" onMouseDown={onClose}>
      <div className="modal schedule-modal" onMouseDown={(e) => e.stopPropagation()}>
        <h3><IClock size={18} /> {t ? "Edit scheduled message" : "Schedule a message"}</h3>
        <div className="modal-body">Send this for you at the time you choose.</div>

        <label className="field-label">Message</label>
        <textarea className="field" rows={3} value={prompt} autoFocus={!prompt}
          placeholder="e.g. Summarize today's top health news in 5 bullet points"
          onChange={(e) => setPrompt(e.target.value)} />

        <label className="field-label">When</label>
        <div className="chip-row">
          {quick.map((q) => (
            <button key={q.label} className={`chip ${picked(q.date) ? "on" : ""}`} onClick={() => setDate(q.date)}>{q.label}</button>
          ))}
        </div>
        <div className="when-row">
          <ICalendar size={16} />
          <input className="field" type="datetime-local" value={toLocalInput(date)}
            onChange={(e) => e.target.value && setDate(new Date(e.target.value))} />
        </div>

        <label className="field-label">Repeat</label>
        <div className="seg">
          {REPEATS.map(([k, l]) => <button key={k} className={repeat === k ? "on" : ""} onClick={() => setRepeat(k)}>{l}</button>)}
        </div>

        <label className="field-label">Where</label>
        <div className="seg">
          {chatId && <button className={inChat ? "on" : ""} onClick={() => setInChat(true)}>In this chat</button>}
          <button className={!inChat || !chatId ? "on" : ""} onClick={() => setInChat(false)}>{repeat === "once" ? "In a new chat" : "A new chat each time"}</button>
        </div>
        {inChat && chatId && init.chatTitle && <div className="muted small-note">Posts into “{init.chatTitle}”.</div>}

        <div className="option-row">
          <span><IGlobe size={15} /> Search the web</span>
          <Toggle on={web} onChange={setWeb} label="Search the web" />
        </div>

        <div className="schedule-summary">
          <IClock size={15} />
          <span>{repeat === "once" ? friendlyTime(date) : `${repeatLabel(repeat, date)} · first on ${friendlyTime(date)}`}</span>
        </div>
        <div className="muted small-note">The application needs to be open at that time. If it's closed, the message is sent as soon as you open it.</div>
        {error && <div className="note"><IWarn size={14} /> {error}</div>}

        <div className="modal-actions">
          <button className="btn ghost" onClick={onClose}>Cancel</button>
          <button className="btn primary" onClick={save} disabled={saving}>{t ? "Save changes" : "Schedule"}</button>
        </div>
      </div>
    </div>,
    document.body,
  );
}

/** The Scheduled page: everything OpenClose will send by itself. */
export function SchedulePage({ tasks, chats, onNew, onEdit, onOpenChat, onError }: {
  tasks: ScheduledTask[];
  chats: { id: string; title: string }[];
  onNew: () => void;
  onEdit: (t: ScheduledTask) => void;
  onOpenChat: (id: string) => void;
  onError: (m: string) => void;
}) {
  const [confirm, setConfirm] = useState<ScheduledTask | null>(null);
  const chatTitle = (id?: string) => chats.find((c) => c.id === id)?.title;
  const act = (p: Promise<unknown>) => p.catch((e) => onError(errText(e)));
  return (
    <div className="scroll">
      <div className="page fade-in" style={{ maxWidth: 880 }}>
        <div className="page-head">
          <div>
            <h1>Scheduled</h1>
            <p>Messages OpenClose sends by itself — a daily news summary, a weekly plan, a reminder.</p>
          </div>
          <button className="btn primary" onClick={onNew}><IPlus size={16} /> New scheduled message</button>
        </div>
        {tasks.length === 0 ? (
          <div className="empty-state">
            <IClock size={34} />
            <h3>Nothing scheduled yet</h3>
            <div>Use the clock button in the message box, or click “New scheduled message”.</div>
          </div>
        ) : tasks.map((t) => {
          const next = new Date(t.next);
          const where = t.chatId ? `in “${chatTitle(t.chatId) ?? "a chat"}”` : t.repeat === "once" ? "in a new chat" : "in a new chat each time";
          return (
            <GlowCard key={t.id} className={`sched-row ${t.enabled ? "" : "off"}`}>
              <div className="sched-main">
                <div className="sched-title">{t.title}</div>
                <div className="sched-meta">
                  <IClock size={14} />
                  {t.enabled
                    ? <>{t.repeat === "once" ? friendlyTime(next) : `${repeatLabel(t.repeat, next)} · next ${friendlyTime(next)}`}</>
                    : t.repeat === "once" && t.lastRun ? <>Sent {when(t.lastRun)}</> : <>Paused</>}
                  <span className="dot-sep">·</span> {where}
                  {t.webSearch && <><span className="dot-sep">·</span><IGlobe size={13} /> web</>}
                  {t.sheetMode && <><span className="dot-sep">·</span><ISheet size={13} /> spreadsheet</>}
                </div>
                {t.lastError && <div className="note"><IWarn size={13} /> Last time: {t.lastError}</div>}
              </div>
              <div className="sched-actions">
                {t.lastChatId && (
                  <button className="icon-btn" title="Open the last result" onClick={() => onOpenChat(t.lastChatId!)}><IExternal size={16} /></button>
                )}
                <button className="icon-btn" title="Send now" onClick={() => act(api.runScheduleNow(t.id))}><IPlay size={15} /></button>
                <button className="icon-btn" title="Edit" onClick={() => onEdit(t)}><IEdit size={16} /></button>
                <button className="icon-btn" title="Delete" onClick={() => setConfirm(t)}><ITrash size={16} /></button>
                <Toggle on={t.enabled} onChange={(v) => act(api.setScheduleEnabled(t.id, v))} label="On or off" />
              </div>
            </GlowCard>
          );
        })}
      </div>
      {confirm && (
        <Confirm title="Delete this scheduled message?" body={<>“{confirm.title}” won't be sent again. Chats it already created are kept.</>}
          onCancel={() => setConfirm(null)}
          onConfirm={() => { act(api.deleteSchedule(confirm.id)); setConfirm(null); }} />
      )}
    </div>
  );
}
