// The changed-files card under coding replies, and the diff view it shares
// with the review card.
import { useMemo, useState } from "react";
import type { Action, Change } from "../lib/types";
import { diffRows, groupChanges, plural, summarizeChanges } from "../lib/changes";
import { size } from "../lib/format";
import { IChevron, IEdit, IMove, IPlus, ITrash } from "./Icons";
import { UndoButtons, useUndo } from "./History";
import { highlight, languageOfPath } from "../lib/highlight";

/** Lines added and removed, e.g. "+12 −3". Zero sides are left out. */
export function Counts({ added, removed }: { added: number; removed: number }) {
  const said = [added > 0 && `${plural(added, "line")} added`, removed > 0 && `${plural(removed, "line")} removed`].filter(Boolean).join(", ");
  return <span className="counts" aria-label={said || "No lines changed"}>
    {added > 0 && <span className="plus">+{added}</span>}
    {removed > 0 && <span className="minus">−{removed}</span>}
  </span>;
}

export function KindIcon({ kind }: { kind: Change["kind"] }) {
  return <span className={`change-kind ${kind}`} aria-hidden="true">
    {kind === "create" ? <IPlus size={13} /> : kind === "delete" ? <ITrash size={13} /> : kind === "move" ? <IMove size={13} /> : <IEdit size={13} />}
  </span>;
}

/** A path with the folder part dimmed so the file name stands out. */
export function FilePath({ path }: { path: string }) {
  const cut = path.lastIndexOf("/") + 1;
  return <span className="change-path" title={path}>
    {cut > 0 && <span className="dir">{path.slice(0, cut)}</span>}<span className="name">{path.slice(cut)}</span>
  </span>;
}

/** The file changes from one reply: a summary, then each file, which opens to
 *  show exactly which lines changed. Updates live while the AI works. Once
 *  the reply is done, `reply` finds it in the undo history. */
export function Changes({ actions, reply }: { actions?: Action[]; reply?: string }) {
  const files = groupChanges(actions);
  const [open, setOpen] = useState<Record<string, boolean>>({});
  const entry = useUndo().entries.find((e) => e.id === reply);
  if (!files.length) return null;
  const undone = new Set(entry?.files.filter((f) => f.undone).map((f) => f.path));
  const added = files.reduce((n, f) => n + f.added, 0);
  const removed = files.reduce((n, f) => n + f.removed, 0);
  const allOpen = files.every((f) => open[f.path]);
  const setAll = (v: boolean) => setOpen(Object.fromEntries(files.map((f) => [f.path, v])));
  return <section className={entry ? `changes ${entry.state}` : "changes"} aria-label="Changed files">
    {/* The whole bar opens the changes, not just the words on its button. */}
    <div className="changes-head" onClick={(e) => { if (!(e.target as Element).closest("button")) setAll(!allOpen); }}>
      <span className="changes-title">{summarizeChanges(files)}</span>
      {entry && entry.state !== "done" && <span className="change-tag">{entry.state === "undone" ? "Undone" : "Partly undone"}</span>}
      <Counts added={added} removed={removed} />
      {entry && <UndoButtons entry={entry} className="changes-toggle" />}
      <button className="changes-toggle" onClick={() => setAll(!allOpen)}>{allOpen ? "Hide changes" : "Show changes"}</button>
    </div>
    {files.map((f) => {
      const shown = !!open[f.path];
      const back = undone.has(f.path);
      return <div className={back ? "change-file undone" : "change-file"} key={f.path}>
        <button className="change-row" aria-expanded={shown} onClick={() => setOpen({ ...open, [f.path]: !shown })}>
          <KindIcon kind={f.kind} />
          <FilePath path={f.path} />
          {back ? <span className="change-tag">Undone</span>
            : f.kind !== "edit" && <span className="change-tag">{tags[f.kind]}</span>}
          {f.size ? <span className="counts">{size(f.size)}</span> : <Counts added={f.added} removed={f.removed} />}
          <IChevron size={15} className="chev" />
        </button>
        {shown && f.changes.map((c, i) => <div key={i}>
          {f.changes.length > 1 && <div className="diff-step">Change {i + 1} of {f.changes.length}</div>}
          <DiffView change={c} />
        </div>)}
      </div>;
    })}
  </section>;
}

const tags = { create: "New", delete: "Removed", move: "Moved", edit: "" };

/** Changed lines, tinted by kind, with line numbers before and after. */
export function DiffView({ change }: { change: Change }) {
  const rows = diffRows(change.diff ?? "");
  // Each line is coloured on its own: a diff mixes old and new lines, so the
  // lines around it may not be the ones it sits between in either file.
  const lang = languageOfPath(change.path);
  const coloured = useMemo(() => lang ? rows.map((r) => r.gap ? "" : highlight(r.text ?? "", lang)) : null, [change.diff, lang]); // eslint-disable-line react-hooks/exhaustive-deps
  return <div className={`diff ${change.kind} ${lang ? "hljs" : ""}`}>
    <div className="diff-body"><div className="diff-rows">
      {rows.map((r, i) => r.gap
        ? <div key={i} className="diff-gap" aria-label="Unchanged lines skipped">⋯</div>
        : <div key={i} className={`diff-line ${r.kind}`}>
          <span className="ln old">{r.old}</span>
          <span className="ln now">{r.now}</span>
          <span className="sign">{r.kind === "add" ? "+" : r.kind === "del" ? "−" : ""}</span>
          {coloured ? <span className="text" dangerouslySetInnerHTML={{ __html: coloured[i] }} /> : <span className="text">{r.text}</span>}
        </div>)}
    </div></div>
    {change.clipped && <div className="diff-note">This change is long, so only its first part is shown.</div>}
    {!rows.length && <div className="diff-note">{change.kind === "move" ? `Moved here from ${change.from ?? "another place"}, unchanged.`
      : change.size ? `${size(change.size)}, not shown line by line.` : "This file is empty."}</div>}
  </div>;
}
