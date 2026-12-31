import { useEffect, useRef, useState, type MutableRefObject } from "react";
import { createPortal } from "react-dom";
import { IChevron, IFolder, IFolderPlus, ICheck, ICode, IPlus, IUndo } from "../components/Icons";
import type { Project, HistoryEntry, UndoOutcome } from "../lib/types";
import { call } from "./bridge";
import { NameBox } from "./parts";

type Choices = {path:string; parent:string; dirs:string[]};
const leaf = (p:string)=>p.split(/[\\/]/).pop() || p;

export function Projects({items,selected,change,open,place,back,refresh,report}: {
  items:Project[]; selected:string[]; change:(ids:string[])=>void;
  /** Shows a project in the code editor. */
  open:(id:string)=>void;
  /** Where a new project goes unless the user picks another folder. */
  place?:string;
  /** Does what Back should do in here, and says whether there was anything. */
  back:MutableRefObject<(()=>boolean)|undefined>; refresh:()=>void; report:(s:string)=>void;
}) {
  const [picker,setPicker]=useState<Choices>();
  const [filter,setFilter]=useState("");
  const [history,setHistory]=useState<HistoryEntry[]>();
  const [busy,setBusy]=useState(false);
  const [confirm,setConfirm]=useState<{item:HistoryEntry; count:number}>();
  const [making,setMaking]=useState<string>(); // the folder a new project goes in, while asking for its name
  const scroll=useRef<HTMLDivElement>(null);
  useEffect(()=>{scroll.current?.scrollTo(0,0);setFilter("");},[picker,history]);

  useEffect(()=>{
    back.current=()=>{if(!making)return false;setMaking(undefined);return true;};
    return ()=>{back.current=undefined;};
  });

  async function run(fn:()=>Promise<void>){
    if(busy)return;
    setBusy(true);
    try {await fn();} finally {setBusy(false);}
  }
  const browse=(path="")=>run(async()=>setPicker(await call<Choices>("browse",{path})));
  function added(p:Project) {
    refresh();setPicker(undefined);setMaking(undefined);
    if(!selected.includes(p.id)) toggle(p.id);
  }
  function create() {
    if(place===undefined) report("Update OpenClose on your computer to make new projects from here.");
    else if(place) setMaking(place);
    else browse(); // pick a folder first
  }
  function toggle(id:string) {
    if(selected.includes(id)) change(selected.filter(f=>f!==id));
    else if(selected.length<8) change([...selected,id]);
    else report("Choose up to eight projects.");
  }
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
        added(await call<Project>("link",{path:picker.path}));
      })}>Add this folder</button>}
      {picker.path && place!==undefined && <button className="row" disabled={busy} onClick={()=>setMaking(picker.path)}><IFolderPlus/>New project in this folder</button>}
      <input type="search" placeholder="Filter folders" value={filter} onChange={e=>setFilter(e.target.value)}/>
      {picker.dirs.filter(p=>matches(leaf(p))).map(p=><button disabled={busy} className="row" key={p} onClick={()=>browse(p)}><IFolder/>{leaf(p)}</button>)}
      {picker.dirs.length===0 && <p className="muted">No subfolders here.</p>}
    </> : <>
      <button className="row" disabled={busy} onClick={create}><IPlus/>New project</button>
      <button className="row" disabled={busy} onClick={()=>browse()}><IFolderPlus/>Add folder<IChevron/></button>
      <p className="muted">Select projects for this chat. Tap <ICode size={14}/> to read and change their files.</p>
      {items.map(p=><div key={p.id} className="line">
        <button className="row" aria-pressed={selected.includes(p.id)} onClick={()=>toggle(p.id)}>
          {selected.includes(p.id)?<ICheck/>:<IFolder/>}<span>{p.name}<small>{p.path}</small></span>
        </button>
        <button aria-label={"Open "+p.name+" in the editor"} onClick={()=>open(p.id)}><ICode/></button>
      </div>)}
      <button className="row" onClick={()=>run(loadHistory)}><IUndo/>Change history</button>
    </>}
    {/* Not in the list, which would cut it off at its edges. */}
    {making && createPortal(<NameBox title="New project" action="Create" close={()=>setMaking(undefined)} done={name=>run(async()=>{
      added(await call<Project>("newproject",{path:making,text:name}));
    })}>
      <p>This makes a folder in <b>{making}</b> on your computer.</p>
      {!picker && <button type="button" className="pill" onClick={()=>{setMaking(undefined);browse(making);}}>Choose another place</button>}
    </NameBox>,document.body)}
  </div>;
}
