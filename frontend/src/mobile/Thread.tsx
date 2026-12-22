import { Fragment, memo, useLayoutEffect, useRef, useState } from "react";
import { ICheck, ICopy, IDownload, IRedo } from "../components/Icons";
import type { Action, Change, LibFile, Source } from "../lib/types";
import { renderMarkdown } from "../lib/markdown";
import { replyParts } from "../lib/reply";
import { streamHtml } from "../lib/reveal";
import { enlarge } from "../lib/enlarge";
import { ReadReply } from "./Reader";
import { call, type Live } from "./bridge";

export type Picture = { id: string; name: string; caption?: string };
export const imageURL = (id: string) => "/image/" + id;

function Diff({change: c}: {change: Change}) {
  return <div className="diff">
    <b>{c.path}</b> <span className="plus">+{c.added}</span> <span className="minus">−{c.removed}</span>
    {c.diff && <pre>{c.diff.split("\n").map((l,i) => <div key={i} className={l.startsWith("+")?"plus":l.startsWith("-")?"minus":""}>{l || " "}</div>)}</pre>}
    {c.clipped && <small>Showing part of this change</small>}
  </div>;
}

function Markdown({text, sources, live}: {text:string; sources?: Source[]; live:boolean}) {
  const node = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    if (live && node.current) streamHtml(node.current, renderMarkdown(text, true));
  },[live,text]);
  return <div ref={node} className="md" dangerouslySetInnerHTML={live ? undefined : {__html:renderMarkdown(text)}}
    onClick={e => {
      const target = (e.target as Element).closest("a, [data-copy]");
      if (!target) { enlarge(e.target as Element); return; }
      e.preventDefault();
      if (target.hasAttribute("data-copy")) {
        navigator.clipboard.writeText(target.parentElement?.querySelector("code")?.textContent ?? "");
        target.textContent="Copied";
        setTimeout(()=>target.textContent="Copy",1400);
      } else {
        const url=target.getAttribute("href") ?? sources?.find(s=>String(s.n)===target.getAttribute("data-cite"))?.url;
        if (url) void call("open",{url});
      }
    }} />;
}

function Attachment({file, zoom}: {file:LibFile; zoom:(p:Picture)=>void}) {
  return file.kind === "image"
    ? <button className="picture" onClick={()=>zoom(file)}><img src={imageURL(file.id)} alt={file.name} loading="lazy"/></button>
    : <button className="chip" onClick={()=>call("save",file)}><IDownload/>{file.name}</button>;
}

function Shot({s, zoom}:{s:NonNullable<Action["shot"]>; zoom:(p:Picture)=>void}) {
  const p={id:s.file,name:s.name || "OpenClose-"+s.file+".png",caption:s.caption};
  return <figure>
    <button className="picture" onClick={()=>zoom(p)}>
      <img src={imageURL(p.id)} alt={s.caption || "Picture"} loading="lazy"/>
    </button>
    {s.caption && <figcaption>{s.caption} {s.page && <button className="source" onClick={()=>call("open",{url:s.page})}>Source ↗</button>}</figcaption>}
  </figure>;
}

export const Row = memo(function Row({m,live=false,thinking,zoom,redo,coding=false}: {
  m:Live; live?:boolean; thinking:boolean; zoom:(p:Picture)=>void; redo?:()=>void; coding?:boolean;
}) {
  const [copied,setCopied]=useState(false);
  if (m.role==="user") return <article className="user">
    {m.attachments?.map(f=><Attachment key={f.id} file={f} zoom={zoom}/>)}
    {m.content && <div className="bubble">{m.content}</div>}
  </article>;
  const steps = m.actions?.filter(a=>!a.shot) ?? [];
  const pictures = (actions: Action[]) => actions.flatMap((a,i)=>a.shot ? [<Shot key={a.shot.file+i} s={a.shot} zoom={zoom}/>] : []);
  const approval=m.approval;
  return <article className="answer">
    {thinking && m.thinking && <details><summary>Thinking</summary><div className="thought">{m.thinking}</div></details>}
    {steps.length>0 && <details><summary>{steps.length} project {steps.length===1?"step":"steps"} · {steps.at(-1)?.label}</summary>
      {steps.map((a,i)=><details key={i}><summary>{a.label}</summary>
        {a.detail && <pre>{a.detail}</pre>}
        {a.change && <Diff change={a.change}/>}
        {a.changes?.map((c,j)=><Diff key={j} change={c}/>)}
        <pre>{a.result}</pre>
      </details>)}
    </details>}
    {coding
      ? replyParts(m.content, m.actions).map((p,i)=>"text" in p
          ? (p.text.trim() ? <Markdown key={i} text={p.text} sources={m.sources} live={live}/> : null)
          : <Fragment key={i}>{pictures(p.shots)}</Fragment>)
      : <>
          {m.content && <Markdown text={m.content} sources={m.sources} live={live}/>}
          {pictures(m.actions ?? [])}
        </>}
    {m.files?.map(f=><Attachment key={f.id} file={f} zoom={zoom}/>)}
    {!!m.sources?.length && <div className="chips">{m.sources.map(s=>
      <button key={s.n} className="chip" onClick={()=>call("open",{url:s.url})}>{s.n} · {s.site || s.title}</button>)}</div>}
    {m.error && <p className="feedback">{m.error}</p>}
    {m.notice && <p className="muted">{m.notice}</p>}
    {approval ? <section className="approval">
      <strong>{approval.text}</strong><pre>{approval.detail}</pre>
      {approval.change && <Diff change={approval.change}/>}
      <div className="line">
        <button className="pill" onClick={()=>call("resolve",{id:approval.requestId,allow:false})}>Decline</button>
        <button className="pill bright" onClick={()=>call("resolve",{id:approval.requestId,allow:true})}>Allow once</button>
      </div>
    </section> : live ? <div className="working"><i/>{m.status || (m.thinking && !m.content ? "Thinking" : "Writing")}</div> :
    <div className="tools">
      {m.content && <button aria-label="Copy reply" onClick={()=>navigator.clipboard.writeText(m.content).then(()=>{
        setCopied(true);setTimeout(()=>setCopied(false),1400);
      })}>{copied?<ICheck/>:<ICopy/>}</button>}
      {!!(m.content || m.actions?.length || m.files?.length || m.sources?.length) && <ReadReply message={m}/>}
      {redo && <button aria-label="Try again" onClick={redo}><IRedo/></button>}
      {m.stats && <small>{Math.round(m.stats.seconds)}s</small>}
    </div>}
  </article>;
});
