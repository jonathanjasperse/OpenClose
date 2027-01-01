import { Fragment, memo, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { ICheck, ICopy, IDownload, IRedo } from "../components/Icons";
import type { Action, Change, LibFile, ModeName, Source } from "../lib/types";
import { when } from "../lib/format";
import { agentAnswers, asksForApp } from "../lib/goal";
import { isLocal } from "../lib/addresses";
import { COPIED_WORD, COPY_WORD, type CodeButtons } from "../lib/codeblock";
import { renderMarkdown } from "../lib/markdown";
import { replyParts } from "../lib/reply";
import { streamHtml } from "../lib/reveal";
import { enlarge } from "../lib/enlarge";
import { ReadReply } from "./Reader";
import { shotPicture, type ChatPicture } from "../lib/pictures";
import { call, type Live } from "./bridge";
import { eachSite, iconURL, looks, nameCites, settle, siteName } from "./sources";

export type Picture = ChatPicture;
export const imageURL = (id: string) => "/image/" + id;

function Diff({change: c}: {change: Change}) {
  return <div className="diff">
    <b>{c.path}</b> <span className="plus">+{c.added}</span> <span className="minus">−{c.removed}</span>
    {c.diff && <pre><code>{c.diff.split("\n").map((l,i) => <span key={i} className={l.startsWith("+")?"plus":l.startsWith("-")?"minus":""}>{l+"\n"}</span>)}</code></pre>}
    {c.clipped && <small>Showing part of this change</small>}
  </div>;
}

function Markdown({text, sources, chat, live, code, run}: {text:string; sources?: Source[]; chat:string; live:boolean; code?:CodeButtons; run?:(commands:string[])=>void}) {
  const node = useRef<HTMLDivElement>(null);
  const named = useRef(new Set<string>());
  useLayoutEffect(() => {
    if (live && node.current) streamHtml(node.current, nameCites(renderMarkdown(text, true), sources, chat, named.current));
  },[live,text,sources,chat]);
  const done = useMemo(() => live ? undefined : {__html:nameCites(renderMarkdown(text,false,code), sources, chat, named.current)},[live,text,sources,chat,code]);
  return <div ref={node} className="md" dangerouslySetInnerHTML={done}
    onClick={e => {
      const target = (e.target as Element).closest("a, [data-copy], [data-run]");
      if (!target) { enlarge(e.target as Element); return; }
      e.preventDefault();
      if (target.hasAttribute("data-run")) run?.(JSON.parse(target.getAttribute("data-run")!));
      else if (target.hasAttribute("data-copy")) {
        navigator.clipboard.writeText(target.closest("pre")?.querySelector("code")?.textContent ?? "");
        target.innerHTML=COPIED_WORD;
        setTimeout(()=>target.innerHTML=COPY_WORD,1400);
      } else if (target.classList.contains("short")) {
        named.current.add(target.getAttribute("data-cite")!);
        target.classList.remove("short");
      } else {
        const url=target.getAttribute("href") ?? sources?.find(s=>String(s.n)===target.getAttribute("data-cite"))?.url;
        // A page on the computer, which the phone's own browser can't reach.
        if (url && isLocal(url)) window.dispatchEvent(new CustomEvent("computer-page",{detail:url}));
        else if (url) void call("open",{url});
      }
    }} />;
}

function Attachment({file, zoom}: {file:LibFile; zoom:(p:Picture)=>void}) {
  return file.kind === "image"
    ? <button className="picture" onClick={()=>zoom(file)}><img src={imageURL(file.id)} alt={file.name} loading="lazy"/></button>
    : <button className="chip" onClick={()=>call("save",file)}><IDownload/>{file.name}</button>;
}

function Shot({s, zoom}:{s:NonNullable<Action["shot"]>; zoom:(p:Picture)=>void}) {
  const p=shotPicture(s);
  return <figure>
    <button className="picture" onClick={()=>zoom(p)}>
      <img src={imageURL(p.id)} alt={s.caption || "Picture"} loading="lazy"/>
    </button>
    {s.caption && <figcaption>{s.caption} {s.page && <button className="source" onClick={()=>call("open",{url:s.page})}>Source ↗</button>}</figcaption>}
  </figure>;
}

function SiteIcon({s, chat}: {s:Source; chat:string}) {
  const src=iconURL(chat,s.url);
  return <span className="site-icon" aria-hidden="true">{siteName(s).slice(0,1).toUpperCase()}{src && <img src={src} alt="" className={looks.get(src)}/>}</span>;
}

/** The websites a reply took something from. The first tap on their icons
 *  shows their names, and a tap on a name opens it. */
function Sources({sources, chat}: {sources:Source[]; chat:string}) {
  const [open,setOpen]=useState(false);
  const list=useRef<HTMLDivElement>(null);
  useEffect(()=>{if(open)list.current?.scrollIntoView({block:"nearest",behavior:"smooth"});},[open]);
  return <>
    <button className="sources" aria-expanded={open} onClick={()=>setOpen(!open)}>
      <span className="site-icons">{eachSite(sources).slice(0,3).map(s=><SiteIcon key={s.n} s={s} chat={chat}/>)}</span>Sources
    </button>
    {open && <div ref={list} className="site-list">{sources.map(s=>
      <button key={s.n} aria-label={"Open "+siteName(s)+", "+s.title} onClick={()=>call("open",{url:s.url})}>
        <SiteIcon s={s} chat={chat}/>
        <span><b>{siteName(s)}</b>{s.title!==siteName(s) && <small>{s.title}</small>}</span>↗
      </button>)}</div>}
  </>;
}

export const Row = memo(function Row({m,chat,live=false,thinking,zoom,redo,kind="chat",code,run}: {
  m:Live; chat:string; live?:boolean; thinking:boolean; zoom:(p:Picture)=>void; redo?:()=>void; kind?:ModeName;
  /** Gives the commands in a coding reply a Run button. */
  code?:CodeButtons; run?:(message:string, commands:string[])=>void;
}) {
  const [copied,setCopied]=useState(false);
  if (m.auto) return <p className="went-on">Went on with the goal by itself · {when(m.created)}</p>;
  if (m.role==="user") return <article className="user">
    {m.attachments?.map(f=><Attachment key={f.id} file={f} zoom={zoom}/>)}
    {m.content && <div className="bubble">{m.content}</div>}
  </article>;
  const steps = m.actions?.filter(a=>!a.shot) ?? [];
  const pictures = (actions: Action[]) => actions.flatMap((a,i)=>a.shot ? [<Shot key={a.shot.file+i} s={a.shot} zoom={zoom}/>] : []);
  const approval=m.approval;
  const [no,yes]=kind==="agent" || asksForApp(approval?.text) ? agentAnswers(approval?.text) : ["Decline","Allow once"];
  return <article className="answer" onLoadCapture={e=>{
    const img=e.target as Element;
    if (img instanceof HTMLImageElement && img.parentElement?.className==="site-icon") settle(img);
  }}>
    {thinking && m.thinking && <details><summary>Thinking</summary><div className="thought">{m.thinking}</div></details>}
    {steps.length>0 && <details><summary>{steps.length} {kind==="agent"?"":"project "}{steps.length===1?"step":"steps"} · {steps.at(-1)?.label}</summary>
      {steps.map((a,i)=><details key={i}><summary>{a.label}</summary>
        {a.detail && <pre><code>{a.detail}</code></pre>}
        {a.change && <Diff change={a.change}/>}
        {a.changes?.map((c,j)=><Diff key={j} change={c}/>)}
        <pre><code>{a.result}</code></pre>
      </details>)}
    </details>}
    {kind==="coding"
      ? replyParts(m.content, m.actions).map((p,i)=>"text" in p
          ? (p.text.trim() ? <Markdown key={i} text={p.text} sources={m.sources} chat={chat} live={live} code={code} run={c=>run?.(m.id,c)}/> : null)
          : <Fragment key={i}>{pictures(p.shots)}</Fragment>)
      : <>
          {m.content && <Markdown text={m.content} sources={m.sources} chat={chat} live={live}/>}
          {pictures(m.actions ?? [])}
        </>}
    {!!m.files?.length && <div className="extras">{m.files.map(f=><Attachment key={f.id} file={f} zoom={zoom}/>)}</div>}
    {m.error && <p className="feedback">{m.error}</p>}
    {m.notice && <p className="muted">{m.notice}</p>}
    {!live && !!m.skills?.length && <p className="muted skills-used">Used {m.skills.length===1?"the skill":"the skills"} {m.skills.join(", ")}</p>}
    {approval ? <section className="approval">
      <strong>{approval.text}</strong><pre className={kind==="agent" || asksForApp(approval.text)?"letter":""}><code>{approval.detail}</code></pre>
      {approval.change && <Diff change={approval.change}/>}
      <div className="line">
        <button className="pill" onClick={()=>call("resolve",{id:approval.requestId,allow:false})}>{no}</button>
        <button className="pill bright" onClick={()=>call("resolve",{id:approval.requestId,allow:true})}>{yes}</button>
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
    {!live && !!m.sources?.length && <Sources sources={m.sources} chat={chat}/>}
  </article>;
});
