// The Memory section in Settings. Chat and coding keep separate lists: the AI
// adds to the chat one by itself after a conversation, and only the user adds
// to the coding one. Each list opens in a window of its own, so that Settings
// stays short however much is remembered.
import { useEffect, useState } from "react";
import type { Memories, Memory, Settings } from "../lib/types";
import { api, errText, on } from "../lib/api";
import { Dialog } from "./Dialog";
import { Toggle } from "./Glow";

export function MemorySection({ settings, save, onError }: {
  settings: Settings; save: (v: Partial<Settings>) => void; onError: (m: string) => void;
}) {
  const [lists, setLists] = useState<Memories | null>(null);
  useEffect(() => {
    const load = () => api.memories().then(setLists).catch((e) => onError(errText(e)));
    load();
    return on("memory", load); // the AI saved something while this was open
  }, [onError]);
  const change = (p: Promise<Memories>) => p.then((l) => { setLists(l); return true; })
    .catch((e) => { onError(errText(e)); return false; });
  if (!lists) return null;
  return (
    <div className="section">
      <span className="label">Memory</span>
      <div className="card">
        <div className="setting">
          <div><div className="t">Remember things from chats</div><div className="d">A couple of minutes after a chat goes quiet, the AI looks back over what you wrote and saves the few things worth knowing next time, such as your work, your projects and how you like answers. It happens on this computer. New chats use what it saved. Files, web pages and coding chats are never read for this.</div></div>
          <Toggle on={!settings.noAutoMemory} onChange={(v) => save({ noAutoMemory: !v })} label="Remember things from chats" />
        </div>
        <List title="Chat memory" list={lists.chat} change={change} coding={false}
          note="Used in every new chat. Add your own, or change what is there."
          empty="Nothing yet." hint="I'm vegetarian, so keep recipes meat-free" />
        <List title="Coding memory" list={lists.coding} change={change} coding
          note="Used only in coding mode. The AI never adds to this list: only you do."
          empty="Nothing yet." hint="Prefer TypeScript and include tests" />
      </div>
    </div>
  );
}

function List({ title, note, empty, hint, list, coding, change }: {
  title: string; note: string; empty: string; hint: string; list: Memory[]; coding: boolean;
  change: (p: Promise<Memories>) => Promise<boolean>;
}) {
  const [draft, setDraft] = useState("");
  const [editing, setEditing] = useState<{ id: string; text: string } | null>(null);
  const [open, setOpen] = useState(false);
  const close = () => { setOpen(false); setEditing(null); };
  return (
    <div className="setting">
      <div>
        <div className="t">{title}</div>
        <div className="d">{note} {list.length ? `${list.length} saved.` : empty}</div>
      </div>
      <button className="btn small" aria-label={`Edit ${title.toLowerCase()}`} aria-haspopup="dialog" onClick={() => setOpen(true)}>Edit</button>
      {open && <Dialog title={title} close={close}>
      <div className="modal-body">{note}</div>
      <form className="project-row" onSubmit={async (e) => {
        e.preventDefault();
        if (draft.trim() && await change(api.addMemory(coding, draft))) setDraft("");
      }}>
        <input className="field" maxLength={400} aria-label={`Add to ${title.toLowerCase()}`} placeholder={hint} value={draft} onChange={(e) => setDraft(e.target.value)} />
        <button className="btn small" disabled={!draft.trim()}>Remember</button>
      </form>
      <div className="memory-list">
        {list.length === 0 && <div className="memory-empty">{empty}</div>}
        {list.map((m) => editing?.id === m.id ? (
          <form className="project-row" key={m.id} onSubmit={async (e) => {
            e.preventDefault();
            if (editing.text.trim() && await change(api.editMemory(m.id, editing.text))) setEditing(null);
          }}>
            <input className="field" autoFocus maxLength={400} aria-label="Change this memory" value={editing.text}
              onChange={(e) => setEditing({ id: m.id, text: e.target.value })}
              onKeyDown={(e) => { if (e.key === "Escape") { e.stopPropagation(); setEditing(null); } }} />
            <button className="btn small" disabled={!editing.text.trim()}>Save</button>
            <button type="button" className="btn small ghost" onClick={() => setEditing(null)}>Cancel</button>
          </form>
        ) : (
          <div className="project-row" key={m.id}>
            <span className="memory-text">{m.text}{m.auto && <small>Saved by the AI</small>}</span>
            <span className="memory-acts">
              <button className="btn small ghost" onClick={() => setEditing({ id: m.id, text: m.text })}>Edit</button>
              <button className="btn small ghost danger" onClick={() => change(api.forgetMemory(m.id))}>Forget</button>
            </span>
          </div>
        ))}
      </div>
      </Dialog>}
    </div>
  );
}
