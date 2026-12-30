// The code editor on the phone: a project's files in a drawer, the open ones
// in tabs, and the same text area and colours as the editor on the computer.
// The files stay on the computer, which checks every save (see SaveFromPhone
// in internal/coding) and keeps what it replaced, so that it can be undone.
import { useEffect, useMemo, useRef, useState, type RefObject, type SyntheticEvent } from "react";
import { CodeArea, type CodeHandle, type CodeReveal } from "../components/CodeArea";
import { FileIcon, FolderIcon } from "../components/FileIcons";
import { IChevron, IClose, IFilePlus, IFolderPlus, ISearch, ISidebar, IUndo } from "../components/Icons";
import { languageName } from "../lib/highlight";
import { buildTree, filterTree, parentsOf, type TreeNode } from "../lib/tree";
import type { FileView, Project, ProjectTree, SaveResult, SearchHit, SearchResults } from "../lib/types";
import { call } from "./bridge";
import { conflict, opened, reference, unsaved, type Tab } from "./tabs";
import { Box, NameBox } from "./parts";

const keys=["{","}","(",")","[","]","<",">","=",";",":",",",".","\"","'","`","/","\\","_","-","+","*","&","|","!","?","#","$","@","%"];
const leaf=(p:string)=>p.slice(p.lastIndexOf("/")+1);
const outer=(p:string)=>p.slice(0,Math.max(0,p.lastIndexOf("/")));
// Buttons beside the text leave the keyboard where it is.
const stay=(e:SyntheticEvent)=>e.preventDefault();

export function Ide({project,projects,hidden,online,saves,changed,back,change,leave,ask,say}: {
  project:Project; projects:Project[]; hidden:boolean; online:boolean;
  /** The computer's version can search and save. */
  saves:boolean;
  /** Something may have changed on the computer. */
  changed:unknown;
  back:RefObject<(()=>boolean)|undefined>;
  change:(id:string)=>void; leave:()=>void; ask:(text:string)=>void; say:(s:string)=>void;
}) {
  const id=project.id;
  const [tree,setTree]=useState<TreeNode[]>();
  const [more,setMore]=useState(false);
  const [wide,setWide]=useState<Set<string>>(new Set()); // folders that are open
  const [drawer,setDrawer]=useState(true);
  const [filter,setFilter]=useState("");
  const [hits,setHits]=useState<SearchResults>();
  const [tabs,setTabs]=useState<Tab[]>([]);
  const [active,setActive]=useState("");
  const [find,setFind]=useState<{query:string;at:number}>();
  const [count,setCount]=useState(0);
  const [cursor,setCursor]=useState({line:1,column:1});
  const [typing,setTyping]=useState(false);
  const [saving,setSaving]=useState(false);
  const [making,setMaking]=useState<"file"|"folder">();
  const [closing,setClosing]=useState("");
  const [reveal,setReveal]=useState<CodeReveal & {path:string}>();
  const code=useRef<CodeHandle|null>(null);
  const tabRow=useRef<HTMLDivElement>(null);
  const latest=useRef(tabs);
  latest.current=tabs;
  const tab=tabs.find(t=>t.path===active);
  const dirty=!!tab && unsaved(tab);
  const patch=(path:string,p:Partial<Tab>|((t:Tab)=>Tab))=>setTabs(ts=>ts.map(t=>t.path!==path?t:typeof p==="function"?p(t):{...t,...p}));

  async function list(){
    const t=await call<ProjectTree>("tree",{id});
    setTree(buildTree(t.items ?? []));setMore(t.more);
  }
  async function load(path:string){
    try {
      const view=await call<FileView>("read",{id,path});
      // Not over what was typed while it was on its way.
      patch(path,t=>unsaved(t)?t:opened(path,view));
    } catch(e) {patch(path,t=>t.view?t:{...t,error:(e as Error).message});}
  }
  function open(path:string,at?:SearchHit){
    if(!tabs.some(t=>t.path===path)){setTabs([...tabs,opened(path)]);void load(path);}
    if(at)setReveal({path,line:at.line,column:at.column,length:filter.trim().length,n:Date.now()});
    setActive(path);setFind(undefined);setDrawer(false);
  }
  function close(path:string){
    const at=tabs.findIndex(t=>t.path===path),rest=tabs.filter(t=>t.path!==path);
    setTabs(rest);setClosing("");
    if(path===active)setActive(rest[Math.min(at,rest.length-1)]?.path ?? "");
    if(!rest.length)setDrawer(true);
  }
  async function save(force=false){
    if(!tab || saving)return;
    if(!online){say("Reconnect to save. What you typed stays here until then.");return;}
    if(!saves){say("Update OpenClose on your computer to save from your phone.");return;}
    const {path,text,version}=tab;
    setSaving(true);
    try {
      const r=await call<SaveResult>("savefile",{id,path,text,version,force});
      patch(path,r.changed?{outside:"changed"}:{saved:text,version:r.version,outside:undefined});
    } catch(e) {say((e as Error).message);}
    finally {setSaving(false);}
  }
  async function make(name:string){
    const folder=making==="folder";
    setMaking(undefined);
    const inside=active && !filter ? outer(active) : "";
    try {
      const path=await call<string>("create",{id,path:name.includes("/") || !inside ? name : inside+"/"+name,dir:folder});
      await list();
      setWide(w=>new Set([...w,...parentsOf(path),...(folder?[path]:[])]));
      if(!folder)open(path);
    } catch(e) {say((e as Error).message);}
  }

  useEffect(()=>{if(online && !hidden)list().catch(e=>say(e.message));},[online,hidden,changed]);
  // The AI, or someone at the computer, may change the open file.
  useEffect(()=>{
    if(!online || hidden || !active)return;
    let over=false;
    async function check(){
      const t=latest.current.find(t=>t.path===active);
      if(document.hidden || !t || t.view?.kind!=="text")return;
      const now=await call<string>("version",{id,path:active}).catch(()=>undefined);
      if(over || now===undefined)return;
      patch(active,t=>conflict(t,now));
      const after=latest.current.find(t=>t.path===active);
      if(now && after && after.version!==now && !unsaved(after))void load(active);
    }
    if(!saves)return;
    void check();
    const timer=setInterval(()=>void check(),4000);
    return ()=>{over=true;clearInterval(timer);};
  },[id,active,online,hidden,changed,saves]);
  useEffect(()=>{tabRow.current?.querySelector(".on")?.scrollIntoView({block:"nearest",inline:"nearest"});},[active,hidden]);
  // Searching the text of the files waits until the typing stops.
  useEffect(()=>{
    setHits(undefined);
    if(filter.trim().length<2 || !online || !saves)return;
    let over=false;
    const t=setTimeout(()=>call<SearchResults>("findin",{id,text:filter}).then(r=>{if(!over)setHits(r);},()=>{}),400);
    return ()=>{over=true;clearTimeout(t);};
  },[filter,online,saves]);
  if(!hidden)back.current=()=>{
    if(closing)setClosing("");
    else if(making)setMaking(undefined);
    else if(find)setFind(undefined);
    else if(drawer && tab)setDrawer(false);
    else return false;
    return true;
  };

  const shown=useMemo(()=>filterTree(tree ?? [],filter,150),[tree,filter]);
  const rows:{node:TreeNode;depth:number;open:boolean}[]=[];
  const walk=(nodes:TreeNode[],depth:number)=>nodes.forEach(node=>{
    const isOpen=node.dir && (wide.has(node.path) || shown.open.has(node.path));
    rows.push({node,depth,open:isOpen});
    if(isOpen)walk(node.children,depth+1);
  });
  walk(shown.nodes,0);
  const fold=(path:string)=>setWide(w=>{const n=new Set(w);if(!n.delete(path))n.add(path);return n;});

  return <section className="ide editor-app" hidden={hidden} aria-label={"Code editor for "+project.name}>
    {drawer && <div className="ide-files">
      <div className="ide-head">
        <label className="ide-project"><b>{project.name}</b>{projects.length>1 && <><IChevron size={14}/>
          <select aria-label="Project" value={id} onChange={e=>change(e.target.value)}>{projects.map(p=><option key={p.id} value={p.id}>{p.name}</option>)}</select></>}</label>
        {saves && <button aria-label="New file" disabled={!online} onClick={()=>setMaking("file")}><IFilePlus size={20}/></button>}
        {saves && <button aria-label="New folder" disabled={!online} onClick={()=>setMaking("folder")}><IFolderPlus size={20}/></button>}
        <button aria-label={tab?"Close the file list":"Back to the chat"} onClick={()=>tab?setDrawer(false):leave()}><IClose size={21}/></button>
      </div>
      <input type="search" value={filter} onChange={e=>setFilter(e.target.value)} placeholder="Find files and text" autoCapitalize="off" autoComplete="off" spellCheck={false}/>
      <div className="files">
        {!tree && <p className="muted">{online?"Loading files…":"Reconnect to see the files."}</p>}
        {rows.map(({node:n,depth,open:o})=><button key={n.path} className={"ide-row"+(n.path===active?" on":"")} style={{paddingLeft:10+depth*16}}
          aria-expanded={n.dir?o:undefined} onClick={()=>n.dir?fold(n.path):open(n.path)}>
          {n.dir?<FolderIcon open={o} size={18}/>:<FileIcon name={n.name} size={18}/>}<span>{n.name}</span>
        </button>)}
        {(more || shown.more) && <p className="muted">There are more files than are listed. Search for the one you need.</p>}
        {!!hits?.hits?.length && <><h3>In the files</h3>
          {hits.hits.map((h,i)=><button key={i} className="ide-hit" onClick={()=>open(h.path,h)}><small>{h.path} · line {h.line}</small><code>{h.text}</code></button>)}
          {hits.more && <p className="muted">Only the first matches are shown.</p>}</>}
        {filter && tree && !rows.length && (hits || filter.trim().length<2) && !hits?.hits?.length && <p className="muted">Nothing matches that.</p>}
      </div>
    </div>}
    <div className="ide-main">
      <div className="ide-head">
        <button aria-label="Files" aria-pressed={drawer} onClick={()=>setDrawer(!drawer)}><ISidebar size={21}/></button>
        <span className="ide-name"><b>{tab?leaf(tab.path):project.name}</b><small>{!online?"Disconnected":tab?(saving?"Saving…":dirty?"Not saved":outer(tab.path) || project.name):"No file open"}</small></span>
        {dirty && <button className="pill bright" disabled={saving} onPointerDown={stay} onMouseDown={stay} onClick={()=>void save()}>Save</button>}
        <button className="pill" onClick={leave}>Chat</button>
      </div>
      {tabs.length>1 && <div className="ide-tabs" ref={tabRow}>{tabs.map(t=><span key={t.path} className={t.path===active?"on":""}>
        <button onClick={()=>{setActive(t.path);setFind(undefined);}}><FileIcon name={leaf(t.path)} size={15}/>{leaf(t.path)}{unsaved(t) && <i/>}</button>
        <button aria-label={"Close "+leaf(t.path)} onClick={()=>unsaved(t)?setClosing(t.path):close(t.path)}><IClose size={14}/></button>
      </span>)}</div>}
      {tab?.outside && <div className="ide-note"><p>{tab.outside==="gone"?"This file is gone from your computer.":"This file changed on your computer since you opened it."}</p>
        {tab.outside==="changed" && <button className="pill" onClick={()=>{patch(tab.path,{text:tab.saved,outside:undefined});void load(tab.path);}}>Take that one</button>}
        <button className="pill" onClick={()=>void save(true)}>Save mine</button></div>}
      {find && <form className="ide-find" onSubmit={e=>{e.preventDefault();setFind({...find,at:find.at+1});}}>
        <input type="search" autoFocus value={find.query} placeholder="Find in this file" autoCapitalize="off" autoComplete="off" spellCheck={false} onChange={e=>setFind({query:e.target.value,at:0})}/>
        <small>{find.query?count?(((find.at%count)+count)%count+1)+" of "+count:"None":""}</small>
        <button type="button" aria-label="Previous match" onClick={()=>setFind({...find,at:find.at-1})}><IChevron size={18} style={{transform:"scaleY(-1)"}}/></button>
        <button aria-label="Next match"><IChevron size={18}/></button>
        <button type="button" aria-label="Close search" onClick={()=>setFind(undefined)}><IClose size={18}/></button>
      </form>}
      <div className="ide-pane" onFocus={()=>setTyping(true)} onBlur={()=>setTyping(false)}>
        {!tab && <p className="nothing">Choose a file from the list.</p>}
        {tab?.error && <p className="nothing">{tab.error}</p>}
        {tab && !tab.view && !tab.error && <p className="nothing">Opening…</p>}
        {tab?.view?.kind==="picture" && <div className="ide-picture"><img src={tab.view.picture} alt={leaf(tab.path)}/></div>}
        {tab?.view && (tab.view.kind==="binary" || tab.view.kind==="large") && <p className="nothing">{tab.view.kind==="large"?"This file is too big to show here.":"This isn’t a text file, so it can’t be shown here."}</p>}
        {tabs.map(t=>t.view?.kind==="text" && <CodeArea key={t.path} path={t.path} text={t.text} visible={t.path===active} onChange={text=>patch(t.path,{text})}
          onCursor={(line,column)=>setCursor({line,column})} query={t.path===active?find?.query ?? "":""} current={find?.at ?? 0} onMatches={setCount} handle={code}
          reveal={reveal?.path===t.path?reveal:undefined} onReveal={()=>setReveal(undefined)}/>)}
      </div>
      {tab?.view?.kind==="text" && (typing ? <div className="desk-keys" onPointerDown={stay} onMouseDown={stay}>
        <button aria-label="Undo typing" onClick={()=>code.current?.undo(false)}><IUndo size={17}/></button>
        <button aria-label="Redo typing" onClick={()=>code.current?.undo(true)}><IUndo size={17} style={{transform:"scaleX(-1)"}}/></button>
        <button onClick={()=>code.current?.indent(false)}>Tab</button>
        <button aria-label="Tab back" onClick={()=>code.current?.indent(true)}>⇤</button>
        <button aria-label="Left" onClick={()=>code.current?.move(-1)}>←</button>
        <button aria-label="Right" onClick={()=>code.current?.move(1)}>→</button>
        {keys.map(k=><button key={k} onClick={()=>code.current?.type(k)}>{k}</button>)}
      </div> : <div className="ide-foot">
        <button aria-label="Find in this file" onClick={()=>setFind(find?undefined:{query:"",at:0})}><ISearch size={19}/></button>
        <small>Line {cursor.line}, column {cursor.column} · {languageName(tab.path)}</small>
        <button className="pill" onPointerDown={stay} onMouseDown={stay} onClick={()=>ask(reference(tab.path,cursor.line,code.current?.selected() ?? ""))}>Ask the AI</button>
      </div>)}
    </div>
    {making && <NameBox title={making==="file"?"New file":"New folder"} action="Create" close={()=>setMaking(undefined)} done={name=>void make(name)}/>}
    {closing && <Box title="Close without saving?" close={()=>setClosing("")}><p>What you changed in {leaf(closing)} would be lost.</p>
      <div className="answers"><button className="pill" onClick={()=>setClosing("")}>Keep open</button><button className="pill bright" onClick={()=>close(closing)}>Close it</button></div></Box>}
  </section>;
}
