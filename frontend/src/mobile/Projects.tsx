import { useEffect, useRef, useState } from "react";
import { IChevron, IDoc, IFolder, IFolderPlus, ICheck, IEye, IUndo } from "../components/Icons";
import type { Project, FileView, ProjectTree, HistoryEntry, UndoOutcome } from "../lib/types";
import { call } from "./bridge";

type Choices = {path:string; parent:string; dirs:string[]};
const leaf = (p:string)=>p.split(/[\\/]/).pop() || p;

export function Projects({items,selected,change,refresh,report}: {
  items:Project[]; selected:string[]; change:(ids:string[])=>void;
  refresh:()=>void; report:(s:string)=>void;
}) {
  const [picker,setPicker]=useState<Choices>();
  const [project,setProject]=useState<Project>();
  const [tree,setTree]=useState<ProjectTree>();
  const [folder,setFolder]=useState("");
  const [file,setFile]=useState<FileView>();
  const [filter,setFilter]=useState("");
  const [history,setHistory]=useState<HistoryEntry[]>();
  const [busy,setBusy]=useState(false);
  const [confirm,setConfirm]=useState<{item:HistoryEntry; count:number}>();
  const scroll=useRef<HTMLDivElement>(null);
  useEffect(()=>{scroll.current?.scrollTo(0,0);setFilter("");},[picker,folder,file,project,history]);

  async function run(fn:()=>Promise<void>){
    if(busy)return;
    setBusy(true);
    try {await fn();} finally {setBusy(false);}
  }
  const browse=(path="")=>run(async()=>setPicker(await call<Choices>("browse",{path})));
  function toggle(id:string) {
    if(selected.includes(id)) change(selected.filter(f=>f!==id));
    else if(selected.length<8) change([...selected,id]);
    else report("Choose up to eight projects.");
  }
  const open=(p:Project)=>run(async()=>{
    const t=await call<ProjectTree>("tree",{id:p.id});
    setTree(t); setProject(p);setFolder("");
  });
  const loadHistory=async()=>setHistory(await call<HistoryEntry[]>("history") || []);
  const undo=(item:HistoryEntry,all=false)=>run(async()=>{
    const o=await call<UndoOutcome>("undo",{id:item.id,redo:item.state==="undone",all});
    setConfirm(undefined);
    if(o.also && !o.done) setConfirm({item,count:o.also});
    else {
      report(o.kept?.length ? "Left files you edited alone. "+o.kept.join(", ") : o.done ? "Change history updated." : "Nothing changed.");
      await loadHistory();
    }
  });
  const matches=(s:string)=>s.toLowerCase().includes(filter.trim().toLowerCase());
  return <div className="projects" ref={scroll}>
    {busy && <p className="muted">Opening…</p>}
    {history ? <>
      <button className="row" onClick={()=>setHistory(undefined)}>‹ Projects</button>
      <h3>Change history</h3>
      {!history.length && <p>No saved changes yet.</p>}
      {history.map(h=><section key={h.id}>
        <strong>{h.title}</strong><p>{h.files.map(f=>f.path).join(", ")}</p>
        {confirm?.item.id===h.id && <p>This also affects {confirm.count} other replies.</p>}
        <button className="pill" disabled={busy} onClick={()=>undo(h,confirm?.item.id===h.id)}>
          {h.state==="undone"?"Redo":"Undo"}{confirm?.item.id===h.id?" all":""}
        </button>
        {confirm?.item.id===h.id && <button className="pill" onClick={()=>setConfirm(undefined)}>Cancel</button>}
      </section>)}
    </> : picker ? <>
      <button className="row" onClick={()=>picker.path ? browse(picker.parent) : setPicker(undefined)}>‹ {picker.path?"Up one level":"Projects"}</button>
      <h3>{picker.path || "This computer"}</h3>
      {picker.path && picker.parent && <button disabled={busy} className="pill bright" onClick={()=>run(async()=>{
        const p=await call<Project>("link",{path:picker.path});
        refresh();setPicker(undefined);
        if(!selected.includes(p.id)) toggle(p.id);
      })}>Add this folder</button>}
      <input type="search" placeholder="Filter folders" value={filter} onChange={e=>setFilter(e.target.value)}/>
      {picker.dirs.filter(p=>matches(leaf(p))).map(p=><button disabled={busy} className="row" key={p} onClick={()=>browse(p)}><IFolder/>{leaf(p)}</button>)}
      {picker.dirs.length===0 && <p className="muted">No subfolders here.</p>}
    </> : project && tree ? <>
      <button className="row" onClick={()=>{
        if (file) setFile(undefined);
        else if (folder) setFolder(folder.slice(0,-1).replace(/[^/]+$/,""));
        else setProject(undefined);
      }}>‹ {file ? "Files":folder?"Up one level":"Projects"}</button>
      <h3>{project.name}/{file?.path ?? folder}</h3>
      {file ? file.kind==="text" ? <pre><code>{file.text}</code></pre> : file.picture ? <img src={file.picture} alt={file.path}/> : <p>Open this file on the computer to view it.</p> : <>
        <input type="search" value={filter} onChange={e=>setFilter(e.target.value)} placeholder="Find a file"/>
        {tree.more && <p>Only the first part of this project is shown.</p>}
        {(tree.items??[]).filter(i=>filter ? matches(i.path) : i.path.startsWith(folder) && !i.path.slice(folder.length).includes("/")).map(i=>
          <button className="row" key={i.path} disabled={busy} onClick={()=>i.dir ? setFolder(i.path+"/") : run(async()=>setFile(await call<FileView>("read",{id:project.id,path:i.path})))}>
            {i.dir?<IFolder/>:<IDoc/>}{filter?i.path:leaf(i.path)}
          </button>)}
      </>}
    </> : <>
      <button className="row" disabled={busy} onClick={()=>browse()}><IFolderPlus/>Add folder<IChevron/></button>
      <p className="muted">Select projects for this chat. Tap the eye to browse files.</p>
      {items.map(p=><div key={p.id} className="line">
        <button className="row" aria-pressed={selected.includes(p.id)} onClick={()=>toggle(p.id)}>
          {selected.includes(p.id)?<ICheck/>:<IFolder/>}<span>{p.name}<small>{p.path}</small></span>
        </button>
        <button aria-label={"View "+p.name} onClick={()=>open(p)}><IEye/></button>
      </div>)}
      <button className="row" onClick={()=>run(loadHistory)}><IUndo/>Change history</button>
    </>}
  </div>;
}
