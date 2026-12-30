// Shows and edits what is made of words or cells: notes, code, Word documents
// and spreadsheets. The computer reads and writes the files. A save says which
// version it is an edit of, so it never overwrites a newer one.
import { useEffect, useMemo, useRef, useState } from "react";
import { ICheck, IEdit } from "../components/Icons";
import { escapeHTML, highlight, languageOfPath } from "../lib/highlight";
import { renderDocument } from "../lib/markdown";
import { call } from "./bridge";
import { ask, fileURL, type Page, type Saved } from "./files";
import { Box, Coming, Nothing } from "./parts";
import { Frame, type Viewing } from "./View";
import { Word } from "./Word";
import { Sheet } from "./Sheet";

/** What an editor hands over to be saved, in one request for each sheet. For a
 *  copy it is everything, because a copy starts from nothing. */
export type Take=(copy:boolean)=>object[];

export function Doc({v}:{v:Viewing}) {
  const {item,online,say}=v;
  const [page,setPage]=useState<Page>();
  const [problem,setProblem]=useState("");
  const [editing,setEditing]=useState(false);
  const [dirty,setDirty]=useState(false);
  const [busy,setBusy]=useState(false);
  const [question,setQuestion]=useState<""|"leave"|"changed">("");
  const take=useRef<Take>(()=>[]);
  async function load() {
    setProblem("");
    try {
      if(!online)throw new Error("Reconnect to your computer to open this file.");
      setPage(await ask<Page>("page",{path:item.path}));
    } catch(e) {
      // The copy kept on the phone, if there is one.
      try {
        const kept=await call<Page>("driveKeptPage",{path:item.path});
        setPage({...kept,readOnly:true,convert:false,why:"This is the copy on your phone. It can be edited when your computer is connected."});
      } catch { setProblem((e as Error).message); }
    }
    setDirty(false);setEditing(false);
  }
  useEffect(()=>{void load();},[]);
  // Once the connection is back, a kept copy gives way to the real file.
  useEffect(()=>{if(online && !dirty && (problem || page?.why?.startsWith("This is the copy")))void load();},[online]);

  async function save(copy=false,leave=false) {
    if(!page || busy)return;
    if(!online){say("Reconnect to your computer to save. Your changes stay here until then.");setQuestion("");return;}
    setBusy(true);setQuestion("");say("");
    try {
      let rev=page.rev, last:Saved|undefined, path=item.path;
      for(const part of take.current(copy)) {
        last=await ask<Saved>("save",{path,rev,copy:copy && !last,...part});
        if(last.changed){setQuestion("changed");return;}
        rev=last.rev;path=last.item.path;
      }
      if(last)v.saved(last.item);
      say(copy?"Saved as "+last?.item.name:"Saved");
      setDirty(false);
      if(leave){v.close();return;}
      if(copy && last){v.open(last.item);return;}
      setPage(await ask<Page>("page",{path,sheet:page.sheet?.grid.name}));
      setEditing(false);
    } catch(e) { say((e as Error).message); }
    finally { setBusy(false); }
  }
  useEffect(()=>{
    v.back.current=()=>{
      if(question)setQuestion("");
      else if(dirty)setQuestion("leave");
      else if(editing)setEditing(false);
      else return false;
      return true;
    };
    return ()=>{v.back.current=undefined;};
  });

  const canEdit=!!page && !page.readOnly && (page.shape==="text" || page.shape==="word") && online;
  const tools=dirty || editing ? <button className="send" aria-label="Save" disabled={busy || !dirty} onClick={()=>save()}><ICheck size={22}/></button>
    : canEdit ? <button aria-label="Edit" onClick={()=>setEditing(true)}><IEdit size={21}/></button> : undefined;
  return <Frame v={{...v,menu:i=>dirty?setQuestion("leave"):v.menu(i)}} tools={tools} note={busy?"Saving…":dirty?"Not saved yet":undefined}>
    {problem ? <Nothing item={item} why={problem} say={say}/> : !page ? <Coming item={item}/>
      : page.shape==="none" ? <Nothing item={item} why={page.why} say={say}/> : <>
      {page.why && <div className="why"><span>{page.why}</span>
        {page.convert && online && <button className="pill" disabled={busy} onClick={()=>{
          setBusy(true);
          ask<Page["item"]>("convert",{path:item.path}).then(i=>{v.saved(i);v.open(i);say("Made "+i.name);},e=>say(e.message)).finally(()=>setBusy(false));
        }}>Make a Word copy</button>}</div>}
      {page.shape==="word" ? <Word page={page} editing={editing && !busy} take={take} touched={()=>setDirty(true)}/>
        : page.shape==="sheet" ? <Sheet key={page.rev} page={page} locked={busy || !online} take={take} touched={setDirty} say={say}/>
        : <Text page={page} editing={editing} busy={busy} take={take} touched={setDirty}/>}
    </>}
    {question==="leave" && <Box title="Save your changes?" close={()=>setQuestion("")}>
      <div className="answers"><button className="pill danger" onClick={()=>{setDirty(false);setQuestion("");v.close();}}>Discard</button>
        <button className="pill bright" onClick={()=>save(false,true)}>Save</button></div>
    </Box>}
    {question==="changed" && <Box title="This file changed on your computer" close={()=>setQuestion("")}>
      <p>It was changed after you opened it here, so nothing has been saved yet. You can keep both by saving yours as a copy{page?.shape==="word"?". The copy has your words and headings, but no pictures":""}.</p>
      <div className="answers"><button className="pill danger" onClick={()=>{setQuestion("");setPage(undefined);void load();}}>Discard mine</button>
        <button className="pill bright" onClick={()=>save(true)}>Save a copy</button></div>
    </Box>}
  </Frame>;
}

function Text({page,editing,busy,take,touched}:{page:Page;editing:boolean;busy:boolean;take:React.MutableRefObject<Take>;touched:(on:boolean)=>void}) {
  const [text,setText]=useState(page.text ?? "");
  useEffect(()=>setText(page.text ?? ""),[page]);
  take.current=()=>[{text}];
  const {path,name}=page.item;
  const markdown=/\.(md|markdown)$/i.test(name);
  const html=useMemo(()=>{
    if(editing)return "";
    const t=page.text ?? "", lang=languageOfPath(name);
    return markdown && t.length<300000 ? renderDocument(t,path) : lang && t.length<200000 ? highlight(t,lang) : escapeHTML(t);
  },[page,editing]);
  const body=useRef<HTMLDivElement>(null);
  useEffect(()=>{
    // Pictures beside the note are loaded from Drive.
    for(const img of body.current?.querySelectorAll<HTMLImageElement>("img[data-src]") ?? [])
      if(img.dataset.src)img.src=fileURL({...page.item,path:img.dataset.src});
  },[html]);
  if(editing)return <textarea className="write" aria-label="Text" autoFocus spellCheck={!languageOfPath(name) || markdown} disabled={busy} value={text}
    onChange={e=>{setText(e.target.value);touched(e.target.value!==page.text);}}/>;
  if(!page.text)return <div className="nothing"><p>This file is empty.</p></div>;
  return <div ref={body} className={"reading "+(markdown?"md":languageOfPath(name)?"code":"words")} dangerouslySetInnerHTML={{__html:html}} onClick={e=>{
    const link=(e.target as Element).closest("a");
    if(!link)return;
    e.preventDefault();
    const url=link.getAttribute("href") ?? "";
    if(/^https?:/i.test(url))void call("open",{url});
    else if(url.startsWith("#"))body.current?.querySelector(`[data-anchor="${CSS.escape(url.slice(1))}"],#${CSS.escape(url.slice(1))}`)?.scrollIntoView();
  }}/>;
}
