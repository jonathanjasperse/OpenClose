import { memo, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent, type MouseEvent } from "react";
import type { Action, Grid, LibFile, Message, Source } from "../lib/types";
import { api, errText } from "../lib/api";
import { COPIED } from "../lib/codeblock";
import { renderMarkdown } from "../lib/markdown";
import { replyParts } from "../lib/reply";
import { streamHtml } from "../lib/reveal";
import { RunContext, markRan } from "../lib/run";
import { enlarge } from "../lib/enlarge";
import { seconds, size } from "../lib/format";
import { GlowCard, Tip } from "./Glow";
import { IBook, ICheck, ICopy, IExternal, IFolder, IRedo, ISave, ISheet, IWarn, fileClass, fileIcon } from "./Icons";
import { ThoughtCard } from "./Thinking";
import { ReplyDetails, Shots } from "./Coding";

/** Markdown with clickable citations, links and buttons on its code. */
export function Markdown({ text, sources, stream }: { text: string; sources?: Source[]; stream?: boolean }) {
  const box = useRef<HTMLDivElement>(null);
  const runner = useContext(RunContext);
  const buttons = runner ? "run" : "icons";
  // A finished message is dropped in whole, as part of the page. Filling it
  // in afterwards left the page briefly shorter when a reply finished, which
  // pulled the scroll position up.
  const html = useMemo(() => (stream ? undefined : { __html: renderMarkdown(text, false, buttons) }), [text, stream, buttons]);
  // While the reply is being written, patch the DOM so each new word pops in.
  useLayoutEffect(() => {
    if (stream && box.current) streamHtml(box.current, renderMarkdown(text, true, buttons));
  }, [text, stream, buttons]);
  const ran = runner?.ran;
  useLayoutEffect(() => {
    if (ran && box.current) markRan(box.current, ran);
  }, [text, stream, buttons, ran]);

  const onClick = (e: MouseEvent<HTMLDivElement>) => {
    const t = e.target as HTMLElement;
    const cite = t.closest("[data-cite]") as HTMLElement | null;
    if (cite) {
      const s = sources?.find((x) => String(x.n) === cite.dataset.cite);
      if (s) api.openURL(s.url);
      e.preventDefault();
      return;
    }
    const copy = t.closest("[data-copy]") as HTMLElement | null;
    if (copy) {
      navigator.clipboard.writeText(copy.closest("pre")?.querySelector("code")?.textContent ?? "");
      if (copy.dataset.copy === "done") return;
      const icon = copy.innerHTML;
      copy.dataset.copy = "done";
      copy.innerHTML = COPIED;
      setTimeout(() => { copy.dataset.copy = "1"; copy.innerHTML = icon; }, 1400);
      return;
    }
    const go = t.closest("[data-run]") as HTMLElement | null;
    if (go) {
      if (e.detail < 2) runner?.run(JSON.parse(go.dataset.run!), go); // a double click runs it once
      return;
    }
    const a = t.closest("a[href]") as HTMLAnchorElement | null;
    if (a) {
      e.preventDefault();
      api.openURL(a.href);
      return;
    }
    enlarge(t);
  };
  const onKey = (e: KeyboardEvent<HTMLDivElement>) => {
    if (e.key === "Enter" && (e.target as HTMLElement).matches("figure.diagram")) enlarge(e.target as HTMLElement);
  };
  // Hovering a citation shows which source it points to.
  const onOver = (e: MouseEvent<HTMLDivElement>) => {
    const cite = (e.target as HTMLElement).closest("[data-cite]") as HTMLElement | null;
    if (cite && !cite.title) {
      const s = sources?.find((x) => String(x.n) === cite.dataset.cite);
      if (s) cite.title = `${s.title}\n${s.site}`;
    }
  };
  return <div className="md" ref={box} onClick={onClick} onKeyDown={onKey} onMouseOver={onOver} dangerouslySetInnerHTML={html} />;
}

export function SourcesRow({ sources }: { sources: Source[] }) {
  if (!sources.length) return null;
  return (
    <div className="sources">
      {sources.map((s) => (
        <button key={s.n} className="source" onClick={() => api.openURL(s.url)} title={`${s.title}\n${s.url}`}>
          <span className="n">{s.n}</span>
          <span className="s">{s.site || s.title}</span>
        </button>
      ))}
    </div>
  );
}

export function FileChip({ f, onOpen }: { f: LibFile; onOpen?: () => void }) {
  return (
    <div className="file-chip" onClick={onOpen ?? (() => api.openFile(f.id))} title={`Open ${f.name}`}>
      <span className={`fi ${fileClass(f.kind)}`}>{fileIcon(f.kind, 17)}</span>
      <span className="nm">
        <div>{f.name}</div>
        <div>{f.kind === "sheet" ? `Spreadsheet${f.rows ? ` · ${f.rows} rows` : ""}` : size(f.size)}</div>
      </span>
    </div>
  );
}

/** A spreadsheet the AI made: live preview with real (calculated) values. */
export function SheetCard({ f, onError }: { f: LibFile; onError: (m: string) => void }) {
  const [grids, setGrids] = useState<Grid[] | null>(null);
  const [tab, setTab] = useState(0);
  useEffect(() => {
    api.sheetPreview(f.id).then(setGrids).catch(() => setGrids([]));
  }, [f.id]);
  const g = grids?.[tab];
  const cols = g ? Math.min(g.numCols, 26) : 0;
  const act = (p: Promise<unknown>) => p.catch((e) => onError(errText(e)));
  return (
    <GlowCard className="file-card">
      <div className="row">
        <span className="fi"><ISheet size={20} /></span>
        <span className="nm">
          <b>{f.name}</b>
          <span>Excel spreadsheet · {f.sheets ?? 1} sheet{(f.sheets ?? 1) === 1 ? "" : "s"}{f.rows ? ` · ${f.rows} rows` : ""}</span>
        </span>
        <button className="btn primary small" onClick={() => act(api.openFile(f.id))}><IExternal size={14} /> Open</button>
        <Tip tip="Save a copy somewhere else, like your Documents folder.">
          <button className="btn small" onClick={() => act(api.saveFileAs(f.id))}><ISave size={14} /> Save a copy</button>
        </Tip>
        <Tip tip="Show the file in its folder" align="right">
          <button className="icon-btn" onClick={() => act(api.revealFile(f.id))} aria-label="Show in folder"><IFolder size={16} /></button>
        </Tip>
      </div>
      {grids && grids.length > 1 && (
        <div className="sheet-tabs seg">
          {grids.map((x, i) => <button key={x.name} className={i === tab ? "on" : ""} onClick={() => setTab(i)}>{x.name}</button>)}
        </div>
      )}
      {g && g.rows.length > 0 && (
        <div className="grid-preview">
          <table>
            <thead>
              <tr>
                <th />
                {Array.from({ length: cols }, (_, i) => <th key={i}>{String.fromCharCode(65 + i)}</th>)}
              </tr>
            </thead>
            <tbody>
              {g.rows.map((r, ri) => (
                <tr key={ri} className={ri === 0 ? "hdr" : ""}>
                  <td className="rn">{ri + 1}</td>
                  {Array.from({ length: cols }, (_, ci) => <td key={ci} title={g.formulas?.[ri]?.[ci] || undefined}>{r[ci] ?? ""}</td>)}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </GlowCard>
  );
}

function CopyButton({ text }: { text: string }) {
  const [done, setDone] = useState(false);
  return (
    <button className="icon-btn" aria-label="Copy" title="Copy" onClick={() => {
      navigator.clipboard.writeText(text);
      setDone(true);
      setTimeout(() => setDone(false), 1400);
    }}>
      {done ? <ICheck size={15} /> : <ICopy size={15} />}
    </button>
  );
}

export const UserMessage = memo(function UserMessage({ m, onImage }: { m: Message; onImage: (src: string) => void }) {
  const atts = m.attachments ?? [];
  const queries = m.searchQueries ?? (m.searchQuery ? [m.searchQuery] : []);
  return (
    <div className="msg user fade-in">
      {atts.length > 0 && (
        <div className="att-row">
          {atts.map((f) => f.kind === "image" ? (
            <img key={f.id} className="att-thumb" src={f.preview || `/files/${f.id}`} alt={f.name} title={f.name} onClick={() => onImage(`/files/${f.id}`)} />
          ) : <FileChip key={f.id} f={f} />)}
        </div>
      )}
      {m.content && <div className="bubble">{m.content}</div>}
      {m.webSearch && queries.length > 0 && (
        <div className="muted" style={{ fontSize: 12, marginTop: 6 }}>
          Searched the web for {queries.map((q, i) => (
            <span key={i}>{i > 0 && (i === queries.length - 1 ? " and " : ", ")}“{q}”</span>
          ))}
        </div>
      )}
      {!!m.skills?.length && <SkillsUsed names={m.skills} />}
    </div>
  );
});

/** The skills the user chose for a message, or that a reply used. */
function SkillsUsed({ names }: { names: string[] }) {
  return <span className="skills-used" title={names.length === 1 ? "The skill used here" : "The skills used here"}><IBook size={13} /> {names.join(", ")}</span>;
}

/** A reply's words, with screenshots in the place the AI sent them. In a
 *  coding reply a screenshot sent while working sits between the text written
 *  before and after it; in a chat reply pictures sit below the answer. */
export function ReplyBody({ text, actions, sources, stream, coding, onImage, onMarkup }: {
  text: string; actions?: Action[]; sources?: Source[]; stream?: boolean; coding?: boolean;
  onImage?: (src: string) => void; onMarkup?: (src: string, caption?: string) => void;
}) {
  const parts = useMemo(() => replyParts(text, actions), [text, actions]);
  if (!coding) {
    if (!text && !actions?.some((a) => a.shot)) return null;
    return <>
      {text && <Markdown text={text} sources={sources} stream={stream} />}
      <Shots actions={actions} onImage={onImage} onMarkup={onMarkup} />
    </>;
  }
  if (!parts.length) return null;
  return <div className="reply-body">
    {parts.map((p, i) => "text" in p
      ? (p.text.trim() ? <Markdown key={i} text={p.text} sources={sources} stream={stream} /> : null)
      : <Shots key={i} actions={p.shots} onImage={onImage} onMarkup={onMarkup} />)}
  </div>;
}

export const AssistantMessage = memo(function AssistantMessage({
  m, coding, agent, showThinking, canRedo, onRedo, onError, onImage, onMarkup,
}: { m: Message; coding?: boolean; agent?: boolean; showThinking: boolean; canRedo: boolean; onRedo: () => void; onError: (s: string) => void;
  onImage?: (src: string) => void; onMarkup?: (src: string, caption?: string) => void }) {
  return (
    <div className="msg assistant fade-in">
      {showThinking && m.thinking && <ThoughtCard coding={coding} text={m.thinking} active={false} secondsTaken={m.thinkingSec} />}
      {m.error && (
        <div className="error-box"><IWarn size={18} /><div>{m.error}</div></div>
      )}
      <ReplyBody text={m.content} actions={m.actions} sources={m.sources} coding={coding} onImage={onImage} onMarkup={onMarkup} />
      {m.sources && m.sources.length > 0 && <SourcesRow sources={m.sources} />}
      {m.files?.map((f) => f.kind === "sheet" ? <SheetCard key={f.id} f={f} onError={onError} /> : f.kind === "image" ? (
        <figure key={f.id} className="shot"><img src={`/files/${f.id}`} alt={f.name} loading="lazy" title="Open full size" onClick={() => onImage?.(`/files/${f.id}`)} /><figcaption><span>{f.name}</span></figcaption></figure>
      ) : <FileChip key={f.id} f={f} />)}
      {m.notice && <div className={`notice ${m.notice === "Stopped." ? "plain" : ""}`}>{m.notice !== "Stopped." && <IWarn size={14} />}{m.notice}</div>}
      <div className="msg-actions">
        {m.content && <CopyButton text={m.content} />}
        {canRedo && (
          <button className="icon-btn" aria-label="Try again" title="Try again" onClick={onRedo}><IRedo size={15} /></button>
        )}
        {m.stats && m.stats.seconds > 0 && <span className="meta">Answered in {seconds(m.stats.seconds)}</span>}
        {!!m.skills?.length && <SkillsUsed names={m.skills} />}
      </div>
      {(coding || agent) && <ReplyDetails actions={m.actions} reply={m.id} agent={agent} />}
    </div>
  );
});
