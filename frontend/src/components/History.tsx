// Undo and redo for the AI's changes to project folders. App keeps the
// history; this shares it with the change cards under replies and with the
// history list, and asks before an undo has to take other replies with it.
import { createContext, useContext, useState, type ReactNode } from "react";
import type { HistoryEntry, Project } from "../lib/types";
import { api, errText } from "../lib/api";
import { summarizeChanges } from "../lib/changes";
import { when } from "../lib/format";
import { Dialog } from "./Dialog";

interface Undo {
  entries: HistoryEntry[];
  /** Undoes a reply's changes, or redoes them. */
  run: (id: string, redo: boolean) => void;
  /** The reply being undone or redone right now, if any. */
  working: string;
}

const UndoContext = createContext<Undo>({ entries: [], run: () => {}, working: "" });
export const useUndo = () => useContext(UndoContext);

/** "notes.txt", "a.txt and b.txt", "a.txt, b.txt and 2 more" */
function names(paths: string[]) {
  const short = paths.map((p) => p.slice(p.lastIndexOf("/") + 1));
  if (short.length <= 2) return short.join(" and ");
  if (short.length === 3) return `${short[0]}, ${short[1]} and ${short[2]}`;
  return `${short[0]}, ${short[1]} and ${short.length - 2} more`;
}

export function UndoProvider({ entries, refresh, toast, children }: {
  entries: HistoryEntry[];
  refresh: () => void;
  toast: (text: string, kind?: "error" | "info") => void;
  children: ReactNode;
}) {
  const [ask, setAsk] = useState<{ id: string; redo: boolean; also: number } | null>(null);
  const [working, setWorking] = useState("");
  const run = async (id: string, redo: boolean, all = false) => {
    setAsk(null);
    setWorking(id);
    try {
      const out = await api.undoChanges(id, redo, all);
      if (!out.done) setAsk({ id, redo, also: out.also ?? 0 });
      else if (out.kept?.length) {
        const one = out.kept.length === 1;
        toast(`${names(out.kept)} ${one ? "was" : "were"} left as ${one ? "it is" : "they are"}, because ${one ? "it" : "they"} changed after the AI's edit.`, "info");
      }
    } catch (e) {
      toast(errText(e));
    } finally {
      setWorking("");
      refresh();
    }
  };
  const n = ask?.also ?? 0;
  return <UndoContext.Provider value={{ entries, run: (id, redo) => run(id, redo), working }}>
    {children}
    {ask && <Dialog title={ask.redo ? "Redo earlier changes too?" : "Undo later changes too?"} close={() => setAsk(null)}>
      <p>{ask.redo
        ? `These changes build on ${n === 1 ? "an earlier reply" : `${n} earlier replies`} you undid, so ${n === 1 ? "it is" : "they are"} redone as well.`
        : `${n === 1 ? "A later reply" : `${n} later replies`} changed the same files, so ${n === 1 ? "it is" : "they are"} undone as well. Files you changed yourself since then are left as they are.`}</p>
      <div className="modal-actions">
        <button className="btn" onClick={() => setAsk(null)}>Cancel</button>
        <button className="btn primary" onClick={() => run(ask.id, ask.redo, true)}>{ask.redo ? "Redo" : "Undo"} all {n + 1}</button>
      </div>
    </Dialog>}
  </UndoContext.Provider>;
}

/** Undo and Redo buttons for one reply, as its state allows. */
export function UndoButtons({ entry, className }: { entry: HistoryEntry; className: string }) {
  const { run, working } = useUndo();
  return <>
    {entry.state !== "done" && <button className={className} disabled={!!working} onClick={() => run(entry.id, true)}>Redo</button>}
    {entry.state !== "undone" && <button className={className} disabled={!!working} onClick={() => run(entry.id, false)}>Undo</button>}
  </>;
}

/** Every reply's changes to project folders, newest first. */
export function HistoryList({ projects, close }: { projects: Project[]; close: () => void }) {
  const { entries } = useUndo();
  const where = (e: HistoryEntry) => {
    const ids = [...new Set(e.files.map((f) => f.project))];
    return ids.map((id) => projects.find((p) => p.id === id)?.name ?? "a removed folder").join(", ");
  };
  return <Dialog title="Undo history" close={close}>
    {entries.length === 0
      ? <p>When the AI changes files in your project folders, each reply's changes show up here so you can undo them.</p>
      : <p>Undo the changes from any reply, or redo them. Files you changed yourself since then are left as they are.</p>}
    <div className="history-list">
      {entries.map((e) => <div className={`history-row ${e.state}`} key={e.id}>
        <div className="history-text">
          <span className="history-title">{e.title || "A deleted chat"}</span>
          <span className="history-note">
            {summarizeChanges(e.files)} in {where(e)} · {when(e.time)}
            {e.state !== "done" && <> · {e.state === "undone" ? "Undone" : "Partly undone"}</>}
          </span>
        </div>
        <UndoButtons entry={e} className="btn small" />
      </div>)}
    </div>
  </Dialog>;
}
