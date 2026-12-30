// Drive: the files in the folder the user picked on their computer. Everything
// is asked for over the paired connection. Copies kept on the phone, transfers
// and the camera are Android's part (Drive.java).
import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { ICamera, ICheck, IChevron, IClock, IClose, ICopy, IDoc, IDownload, IDrive, IEdit, IExternal, IFilePlus, IFolder, IFolderPlus, IInfo, ILibrary, IMore, IMove, IPhone, IPlus,
  IRedo, IScan, ISearch, IShare, ISheet, ISidebar, ISort, IStar, ITasks, ITrash, IUndo, IUpload } from "../components/Icons";
import { call } from "./bridge";
import { ask, crumbs, day, inside, kindNames, leaf, onDrive, parent, progress, room, sorted, stem, type Details, type Item, type Order, type Status, type Transfer, type Trashed, type Usage } from "./files";
import { Box, KindIcon, Left, NameBox, Small } from "./parts";
import { Scan, type Shot } from "./Scan";
import { Viewer, type Back } from "./View";
import "./drive.css";

type Tab="files"|"recent"|"starred"|"offline"|"search"|"trash"|"storage";
const titles:Record<Tab,string>={files:"Drive",recent:"Recent",starred:"Starred",offline:"On this phone",search:"Search",trash:"Trash",storage:"Storage"};
const files=(n:number)=>n===1?"1 item":n+" items";
const settings=(()=>{try{return JSON.parse(localStorage.getItem("drive") ?? "{}");}catch{return {};}})() as {order?:Order;grid?:boolean};
const remember=(s:typeof settings)=>{Object.assign(settings,s);try{localStorage.setItem("drive",JSON.stringify(settings));}catch{/* It starts afresh next time. */}};
// Leaving for a chat and coming back returns to the same place.
const place:{tab:Tab;path:string}={tab:"files",path:""};
let keeping=false;

/** Brings copies on the phone up to date with files that changed. */
async function freshen() {
  if(keeping)return;
  keeping=true;
  try {
    const kept=await call<Item[]>("driveKept");
    if(!kept.length)return;
    for(const now of await ask<Item[]|null>("find",{paths:kept.map(k=>k.path)}) ?? []) {
      const old=kept.find(k=>k.path===now.path);
      if(old && !now.dir && (old.modified!==now.modified || old.size!==now.size))await call("driveKeep",{item:now});
    }
  } catch { /* The next change or connection tries again. */ }
  finally { keeping=false; }
}

interface Props { online:boolean; address:string; problem:string; back:Back; connection:()=>void; say:(s:string)=>void;
  /** How many files another app has shared, until a folder is chosen. */
  shared:number; tookShared:()=>void }

export function Drive({online,address,problem:lost,back,connection,say,shared,tookShared}:Props) {
  const [tab,setTab]=useState<Tab>(place.tab);
  const [path,setPath]=useState(place.path);
  const [status,setStatus]=useState<Status>();
  const [items,setItems]=useState<Item[]>();
  const [trash,setTrash]=useState<Trashed[]>();
  const [usage,setUsage]=useState<Usage>();
  const [more,setMore]=useState(false);           // there are more results than shown
  const [problem,setProblem]=useState("");
  const [kept,setKept]=useState<Set<string>>(new Set());
  const [order,setOrder]=useState<Order>(settings.order ?? {by:"name",down:false});
  const [grid,setGrid]=useState(!!settings.grid);
  const [shown,setShown]=useState(200);
  const [query,setQuery]=useState("");
  const [kind,setKind]=useState("");
  const [picked,setPicked]=useState<Set<string>>();
  const [menu,setMenu]=useState<Item[]>();
  const [box,setBox]=useState<ReactNode>();
  const [side,setSide]=useState(false);
  const [adding,setAdding]=useState(false);
  const [moving,setMoving]=useState<{items:Item[];copy:boolean}>();
  const [info,setInfo]=useState<Details>();
  const [seen,setSeen]=useState<{item:Item;list:Item[]}>();
  const [scan,setScan]=useState<Shot>();
  const [transfers,setTransfers]=useState<Transfer[]>([]);
  const [listing,setListing]=useState(false);
  const [busy,setBusy]=useState("");
  const [choosing,setChoosing]=useState(false);
  const serial=useRef(0);
  const viewBack=useRef<(()=>boolean)|undefined>(undefined);
  const body=useRef<HTMLDivElement>(null);
  place.tab=tab==="search"?"files":tab;place.path=path;
  const close=useCallback(()=>setBox(undefined),[]);

  const readKept=useCallback(async()=>{const k=await call<Item[]>("driveKept");setKept(new Set(k.map(i=>i.path)));return k;},[]);
  const load=useCallback(async()=>{
    const n=++serial.current, current=()=>n===serial.current;
    try {
      const k=await readKept();
      if(tab==="offline"){if(current()){setItems(k);setProblem("");}return;}
      if(!online)return;
      const s=await ask<Status>("status");
      if(!current())return;
      setStatus(s);
      if(!s.folder || s.missing){setItems(undefined);return;}
      if(tab==="trash"){const t=await ask<Trashed[]|null>("trashed");if(current())setTrash(t ?? []);}
      else if(tab==="storage"){const u=await ask<Usage>("storage");if(current())setUsage(u);}
      else if(tab==="search") {
        if(!query.trim() && !kind){setItems([]);setMore(false);}
        else {const f=await ask<{items:Item[]|null;more:boolean}>("search",{query,kind});if(current()){setItems(f.items ?? []);setMore(f.more);}}
      } else {
        const list=await ask<Item[]|null>(tab==="files"?"list":tab,{path});
        if(current())setItems(list ?? []);
      }
      if(current())setProblem("");
    } catch(e) { if(current()){setProblem((e as Error).message);setItems(undefined);} }
  },[tab,path,online,query,kind,readKept]);
  // Typing waits a moment, and a new place starts empty.
  useEffect(()=>{const t=setTimeout(load,tab==="search"?250:0);return ()=>clearTimeout(t);},[load]);
  useEffect(()=>{setItems(undefined);setProblem("");setPicked(undefined);setShown(200);setMore(false);body.current?.scrollTo(0,0);},[tab,path]);
  useEffect(()=>{if(online)void freshen().then(readKept);},[online,readKept]);
  useEffect(()=>{void call<Transfer[]>("driveTransfers").then(setTransfers);},[]);
  const latest=useRef(load);latest.current=load;
  useEffect(()=>{
    let timer=0, arrived=0;
    const soon=(ms:number)=>{clearTimeout(timer);timer=window.setTimeout(()=>void latest.current(),ms);};
    const off=onDrive(({type,data})=>{
      if(type==="changed"){if(data)say(data as string);soon(300);void freshen();}
      if(type==="transfers") {
        const list=data as Transfer[];setTransfers(list);
        const now=list.filter(t=>t.up && t.state==="done").length;
        if(now>arrived)soon(400);
        arrived=now;
      }
    });
    return ()=>{off();clearTimeout(timer);};
  },[]);

  const show=(t:Tab,p=path)=>{setTab(t);setPath(p);setSide(false);if(t!=="search"){setQuery("");setKind("");}};
  /** Does something on the computer, and says how it went. */
  async function run<T>(doing:string, fn:()=>Promise<T>, done=""): Promise<T|undefined> {
    setBusy(doing);
    try {
      const r=await fn();
      say((r as {later?:boolean})?.later ? "Your computer goes on with this. The list updates when it is done." : done);
      await latest.current();
      return r;
    } catch(e) { say((e as Error).message);void latest.current(); }
    finally { setBusy(""); }
  }
  const order_=(o:Order)=>{setOrder(o);remember({order:o});};
  const visible=items && (tab==="recent" || tab==="search" ? items : sorted(items,order));
  const chosen=(visible ?? []).filter(i=>picked?.has(i.path));
  const pick=(i:Item)=>setPicked(p=>{const n=new Set(p);if(!n.delete(i.path))n.add(i.path);return n.size?n:undefined;});
  function open(i:Item) {
    if(picked){pick(i);return;}
    if(i.dir){show("files",i.path);return;}
    setSeen({item:i,list:i.kind==="image" ? (visible ?? [i]).filter(x=>x.kind==="image") : [i]});
  }

  // ---- what can be done with items
  const end=()=>{setMenu(undefined);setPicked(undefined);};
  const after=(list:Item[])=>{if(seen && list.some(i=>i.path===seen.item.path))setSeen(undefined);};
  const rename=(i:Item)=>setBox(<NameBox title="Rename" value={stem(i)} action="Rename" close={close} done={name=>{
    close();
    void run("Renaming…",async()=>{
      const now=await ask<Item>("rename",{path:i.path,name:name+i.name.slice(stem(i).length)});
      await call("driveMoved",{from:i.path,to:now.path});
      setSeen(s=>s?.item.path===i.path?{item:now,list:[now]}:s);
    });
  }}/>);
  const star=(list:Item[])=>{const on=!list.every(i=>i.star);end();void run("",()=>ask("star",{paths:list.map(i=>i.path),on}),on?"Starred":"Star removed").then(()=>setSeen(s=>s && list.some(i=>i.path===s.item.path)?{...s,item:{...s.item,star:on}}:s));};
  const remove=(list:Item[])=>{end();after(list);void run("Moving to trash…",()=>ask("trash",{paths:list.map(i=>i.path)}),(list.length===1?`“${list[0].name}”`:files(list.length))+" moved to trash");};
  const send=(list:Item[],how:"driveSend"|"driveOpen")=>{end();setBusy("Getting the file…");call(how,{items:list}).catch(e=>say(e.message)).finally(()=>setBusy(""));};
  const download=(list:Item[])=>{end();call("driveDownload",{items:list}).then(()=>say("Saving to your phone’s Downloads"),e=>say(e.message));};
  async function keep(list:Item[]) {
    end();
    const off=list.every(i=>kept.has(i.path));
    setBusy(off?"Removing…":"Saving on your phone…");
    try {
      if(off)await call("driveUnkeep",{paths:list.map(i=>i.path)});
      else for(const item of list)if(!kept.has(item.path))await call("driveKeep",{item});
      say(off?"Removed from this phone. It is still in Drive.":"Opens without a connection from now on");
    } catch(e) { say((e as Error).message); }
    finally { setBusy("");void latest.current(); }
  }
  async function details(i:Item){end();setBusy("Opening…");try{setInfo(await ask<Details>("details",{path:i.path}));}catch(e){say((e as Error).message);}finally{setBusy("");}}
  function moveTo(to:string) {
    const {items:list,copy}=moving!;
    setMoving(undefined);end();
    if(!copy)after(list);
    void run(copy?"Copying…":"Moving…",async()=>{
      const r=await ask<{later:boolean}>(copy?"copy":"move",{paths:list.map(i=>i.path),to});
      if(!copy && !r.later)for(const i of list)await call("driveMoved",{from:i.path,to:(to?to+"/":"")+i.name});
      return r;
    },(copy?"Copied to ":"Moved to ")+(leaf(to) || "Drive"));
  }

  // ---- adding
  const add=async(what:string)=>{
    setAdding(false);
    try {
      if(what==="upload")await call("drivePick",{folder:path});
      else if(what==="photo" || what==="scan") {
        const s=await call<Shot|false>("driveCamera");
        if(!s)return;
        if(what==="scan")setScan(s);else await call("driveSendPhoto",{id:s.id,folder:path});
      } else {
        const names:Record<string,[string,string]>={folder:["New folder",""],document:["New document","Document"],sheet:["New spreadsheet","Spreadsheet"],note:["New note","Note"]};
        setBox(<NameBox title={names[what][0]} value={names[what][1]} action="Create" close={close} done={name=>{
          close();
          void run("Creating…",()=>ask<Item>(what==="folder"?"folder":"new",{path,name,kind:what})).then(i=>{if(i && !i.dir)setSeen({item:i,list:[i]});});
        }}/>);
      }
    } catch(e) { say((e as Error).message); }
  };

  useEffect(()=>{
    back.current=()=>{
      if(box)setBox(undefined);
      else if(moving)setMoving(undefined);
      else if(menu)setMenu(undefined);
      else if(info)setInfo(undefined);
      else if(scan)setScan(undefined);
      else if(shared)cancelShared();
      else if(choosing)setChoosing(false);
      else if(seen){if(!viewBack.current?.())setSeen(undefined);}
      else if(listing)setListing(false);
      else if(adding)setAdding(false);
      else if(side)setSide(false);
      else if(picked)setPicked(undefined);
      else if(tab==="files" && path)setPath(parent(path));
      else if(tab!=="files")show("files");
      else return false;
      return true;
    };
    return ()=>{back.current=undefined;};
  });
  const cancelShared=()=>{tookShared();void call("driveShared",{cancel:true});};

  const moved=progress(transfers);
  // What arrived safely needs no attention, and leaves by itself.
  const settled=!moved.busy && !moved.failed && transfers.length>0 && !listing;
  useEffect(()=>{
    if(!settled)return;
    const t=setTimeout(()=>{setTransfers([]);void call("driveClear");},6000);
    return ()=>clearTimeout(t);
  },[settled]);
  const ready=online && !!status?.folder && !status.missing;
  const free=status?.total ? `${room(status.free)} free of ${room(status.total)}` : "";
  const title=tab==="files" && path ? leaf(path) : titles[tab];
  const row=(i:Item)=><div className="file" key={i.path} data-picked={picked?.has(i.path) || undefined}>
    <button className="open" onClick={()=>open(i)} onContextMenu={e=>{e.preventDefault();pick(i);}}>
      {picked?.has(i.path) ? <span className="small tick"><ICheck/></span> : <Small item={i} big={grid}/>}
      <span className="words"><b>{i.name}</b><small>
        {i.star && <IStar size={12} fill="currentColor"/>}{kept.has(i.path) && tab!=="offline" && <IPhone size={13}/>}
        {tab==="files" || grid ? "" : (parent(i.path) || "Drive")+" · "}{day(i.modified)}{i.dir?"":" · "+room(i.size)}</small></span>
    </button>
    {!picked && <button className="dots" aria-label={"Options for "+i.name} onClick={()=>setMenu([i])}><IMore size={19}/></button>}
  </div>;

  const actions=(list:Item[])=>{
    const one=list.length===1 ? list[0] : undefined, whole=list.every(i=>!i.dir), here=list.every(i=>kept.has(i.path));
    const act=(name:string,Icon:(p:{size?:number})=>ReactNode,fn:()=>void,danger=false)=>
      <button key={name} className={"row"+(danger?" danger":"")} onClick={fn}><Icon size={20}/>{name}</button>;
    return <>
      {whole && act("Share",IShare,()=>send(list,"driveSend"))}
      {one && !one.dir && act("Open with another app",IExternal,()=>send(list,"driveOpen"))}
      {whole && act(here?"Remove from this phone":"Keep on this phone",IPhone,()=>keep(list))}
      {online && <>
        {act(list.every(i=>i.star)?"Remove star":"Add star",IStar,()=>star(list))}
        {act(one?.dir?"Save to phone as a zip":"Save to Downloads",IDownload,()=>download(list))}
        {one && act("Rename",IEdit,()=>{end();rename(one);})}
        {act("Move",IMove,()=>{setMenu(undefined);setMoving({items:list,copy:false});})}
        {act("Copy",ICopy,()=>{setMenu(undefined);setMoving({items:list,copy:true});})}
        {one && act("Details and earlier versions",IInfo,()=>details(one))}
        {one && tab!=="files" && act("Show in its folder",IFolder,()=>{end();setSeen(undefined);show("files",parent(one.path));})}
        {act("Move to trash",ITrash,()=>remove(list),true)}
      </>}
    </>;
  };

  return <>
    {picked ? <header>
      <button aria-label="Cancel selection" onClick={()=>setPicked(undefined)}><IClose size={22}/></button>
      <div className="heading"><b>{chosen.length} selected</b><small>{room(chosen.reduce((n,i)=>n+(i.dir?0:i.size),0))}</small></div>
      <button aria-label="Select all" onClick={()=>setPicked(new Set(visible!.map(i=>i.path)))}><ITasks size={21}/></button>
    </header> : tab==="search" ? <header>
      <button aria-label="Close search" onClick={()=>show("files")}><Left/></button>
      <input type="search" className="find" autoFocus placeholder="Search in Drive" value={query} onChange={e=>setQuery(e.target.value)}/>
    </header> : <header>
      {tab==="files" && path ? <button aria-label="Up one folder" onClick={()=>setPath(parent(path))}><Left/></button>
        : <button aria-label="Open sidebar" onClick={()=>setSide(true)}><ISidebar size={23}/></button>}
      <button className="heading" onClick={()=>online?show("storage"):connection()}><b>{title}</b>
        <small><i className={online?"connected":""}/>{!address?"Pair your computer":!online?"Reconnecting…":free || (status && !status.folder?"No folder chosen":"Connected")}</small></button>
      <button aria-label="Search" disabled={!ready} onClick={()=>show("search")}><ISearch size={22}/></button>
    </header>}

    <div className="drive">
      {!picked && tab!=="search" && tab!=="trash" && tab!=="storage" && <div className="modes tabs">
        {(["files","recent","starred","offline"] as Tab[]).map(t=><button key={t} aria-pressed={tab===t} onClick={()=>show(t,t==="files" && tab==="files"?"":path)}>{t==="files"?"Files":t==="offline"?"Offline":titles[t]}</button>)}
      </div>}
      {tab==="search" && <div className="chips">{["image","video","pdf","document","sheet","audio","folder"].map(k=>
        <button className="chip" key={k} aria-pressed={kind===k} onClick={()=>setKind(kind===k?"":k)}>{k==="folder"?"Folders":kindNames[k]}</button>)}</div>}
      {tab==="files" && ready && path.includes("/") && <div className="crumbs"><button onClick={()=>setPath("")}>Drive</button>
        {crumbs(path).slice(0,-1).map(c=><span key={c.path}>›<button onClick={()=>setPath(c.path)}>{c.name}</button></span>)}</div>}
      {!!visible?.length && tab!=="trash" && tab!=="storage" && <div className="order">
        {tab==="recent" || tab==="search" ? <small>{files(visible.length)}{more?" · The first ones are shown":""}</small> : <label><ISort size={16}/><span>{order.by==="name"?"Name":order.by==="size"?"Size":"Date changed"} {order.down?"↓":"↑"}</span>
          <select aria-label="Sort by" value={order.by+(order.down?"-":"")} onChange={e=>{const v=e.target.value;order_({by:v.replace("-","") as Order["by"],down:v.endsWith("-")});}}>
            <option value="name">Name, A to Z</option><option value="name-">Name, Z to A</option><option value="modified-">Newest first</option>
            <option value="modified">Oldest first</option><option value="size-">Largest first</option><option value="size">Smallest first</option></select></label>}
        <button aria-label={grid?"Show as a list":"Show as pictures"} onClick={()=>{setGrid(!grid);remember({grid:!grid});}}>{grid?<ITasks size={19}/>:<ILibrary size={18}/>}</button>
      </div>}
      <div className="files" ref={body} onScroll={e=>{const s=e.currentTarget;if(s.scrollTop+s.clientHeight*2>s.scrollHeight && shown<(visible?.length ?? 0))setShown(shown+200);}}>
        {!online && tab!=="offline" ? <div className="empty"><h1>{address?"Can’t reach your computer":"Your own Drive"}</h1>
          <p>{lost || (address?"Files you kept on this phone are under Offline.":"Pair with your desktop to keep your files on your own computer and reach them from anywhere.")}</p>
          <button className="pill" onClick={connection}>{address?"Connection settings":"Pair computer"}</button></div>
        : problem ? <div className="empty"><p>{problem}</p><button className="pill" onClick={()=>load()}>Try again</button>{path && tab==="files" && <button className="pill" onClick={()=>setPath("")}>Go to Drive</button>}</div>
        : tab!=="offline" && status && !status.folder ? <div className="empty"><h1>Choose where Drive keeps files</h1>
          <p>Pick a folder on your computer. Everything you add on your phone is saved there, and nothing goes through a cloud service.</p>
          <button className="pill bright" onClick={()=>setChoosing(true)}>Choose a folder</button></div>
        : tab!=="offline" && status?.missing ? <div className="empty"><h1>The folder can’t be opened</h1>
          <p>{status.folder} isn’t available. Connect the disk it is on, or choose another folder.</p><button className="pill" onClick={()=>setChoosing(true)}>Choose a folder</button></div>
        : tab==="trash" ? <TrashList list={trash} run={run} box={setBox}/>
        : tab==="storage" ? <Storage usage={usage} open={open} show={show} choose={()=>setChoosing(true)}/>
        : !visible ? <p className="muted wait">Opening…</p>
        : !visible.length ? <div className="empty"><p>{tab==="search" ? (query || kind?"Nothing found.":"Search by name, or choose a kind of file.") : tab==="starred" ? "Star files and folders to find them here."
            : tab==="offline" ? "Files you keep on this phone open without a connection. Choose Keep on this phone in a file’s options." : tab==="recent" ? "Files you add or change appear here." : "This folder is empty."}</p>
          {tab==="files" && <button className="pill" onClick={()=>setAdding(true)}><IPlus size={17}/>Add something</button>}</div>
        : <div className={grid?"grid":"rows"}>{visible.slice(0,shown).map(row)}</div>}
      </div>
      {tab==="files" && ready && !picked && !problem && <button className="add" aria-label="New" onClick={()=>setAdding(true)}><IPlus size={24}/>New</button>}
      {picked && <div className="acts">
        {chosen.every(i=>!i.dir) && <button aria-label="Share" onClick={()=>send(chosen,"driveSend")}><IShare size={21}/></button>}
        {online && <><button aria-label="Star" onClick={()=>star(chosen)}><IStar size={21}/></button>
          <button aria-label="Move" onClick={()=>setMoving({items:chosen,copy:false})}><IMove size={21}/></button>
          <button aria-label="Move to trash" onClick={()=>remove(chosen)}><ITrash size={21}/></button></>}
        <button aria-label="More" onClick={()=>setMenu(chosen)}><IMore size={21}/></button>
      </div>}
      {(busy || moved.text) && <button className="moving" onClick={()=>!busy && setListing(true)}>
        <span>{busy || moved.text}</span>{!busy && moved.busy && <progress max={100} value={moved.share}/>}{!busy && <IChevron size={16} style={{transform:"rotate(180deg)"}}/>}</button>}
    </div>

    {side && <div className="shade" onClick={()=>setSide(false)}><aside onClick={e=>e.stopPropagation()}>
      <div className="line"><h2>Drive</h2><button aria-label="Close" onClick={()=>setSide(false)}><IClose size={23}/></button></div>
      <div className="list">
        <button className="row" onClick={()=>show("files","")}><IDrive size={20}/>Files</button>
        <button className="row" onClick={()=>show("recent")}><IClock size={20}/>Recent</button>
        <button className="row" onClick={()=>show("starred")}><IStar size={20}/>Starred</button>
        <button className="row" onClick={()=>show("offline")}><IPhone size={20}/>On this phone</button>
        <button className="row" disabled={!ready} onClick={()=>show("trash")}><ITrash size={20}/>Trash</button>
        <button className="row" onClick={()=>{setSide(false);setListing(true);}}><IUpload size={20}/>Uploads and downloads</button>
        <button className="storage" disabled={!ready} onClick={()=>show("storage")}><b>Storage</b>
          {status?.total ? <><progress max={status.total} value={status.total-status.free}/><small>{free}</small></> : <small>{online?"No folder chosen":"Connect to your computer to see it"}</small>}</button>
      </div>
    </aside></div>}

    {adding && <Bottom close={()=>setAdding(false)} title={path?`New in ${leaf(path)}`:"New"}>
      <div className="new">{([["folder","Folder",IFolderPlus],["upload","Upload files",IUpload],["photo","Take photo",ICamera],["scan","Scan paper",IScan],["document","Document",IDoc],["sheet","Spreadsheet",ISheet],["note","Note",IFilePlus]] as const)
        .map(([what,name,Icon])=><button key={what} onClick={()=>add(what)}><span><Icon size={24}/></span>{name}</button>)}</div>
    </Bottom>}
    {listing && <Bottom close={()=>setListing(false)} title="Uploads and downloads">
      {!transfers.length && <p className="muted">Nothing is on its way.</p>}
      {transfers.map(t=><div className="transfer" key={t.id}>{t.up?<IUpload size={19}/>:<IDownload size={19}/>}
        <div><b>{t.name}</b><small>{t.state==="running" ? room(t.done)+(t.total>0?" of "+room(t.total):"") : t.state==="waiting" ? "Waiting" : t.state==="done" ? (t.up?"In "+(leaf(t.path) || "Drive"):"In your phone’s Downloads") : t.state==="stopped" ? "Stopped" : t.problem}</small>
          {t.state==="running" && t.total>0 && <progress max={t.total} value={t.done}/>}</div>
        {t.state==="failed" ? <button aria-label="Try again" onClick={()=>call("driveRetry",{id:t.id})}><IRedo size={19}/></button>
          : (t.state==="running" || t.state==="waiting") && <button aria-label={"Stop "+t.name} onClick={()=>call("driveStop",{id:t.id})}><IClose size={19}/></button>}
      </div>)}
      {transfers.some(t=>t.state!=="running" && t.state!=="waiting") && <button className="pill" onClick={()=>{void call("driveClear");if(!moved.busy)setListing(false);}}>Clear finished</button>}
    </Bottom>}

    {seen && <Viewer list={seen.list} item={seen.item} online={online} back={viewBack} say={say} menu={i=>setMenu([i])}
      close={()=>setSeen(undefined)} open={i=>setSeen(s=>({item:i,list:s?.list.some(x=>x.path===i.path)?s.list:[i]}))}
      saved={i=>{setSeen(s=>s?.item.path===i.path?{item:i,list:s.list.map(x=>x.path===i.path?i:x)}:s);void latest.current();void freshen().then(readKept);}}/>}
    {scan && <Scan first={scan} folder={path} say={say} close={()=>setScan(undefined)}/>}
    {info && <Info info={info} close={()=>setInfo(undefined)} revert={v=>{
      setInfo(undefined);after([info]);void run("Restoring…",()=>ask("revert",{path:info.path,id:v}),"The earlier version is back. The one it replaced is kept too.");
    }}/>}
    {menu && <Bottom close={()=>setMenu(undefined)} title={menu.length===1?menu[0].name:files(menu.length)} lead={menu.length===1?<Small item={menu[0]}/>:undefined}>{actions(menu)}</Bottom>}
    {moving && <Folders title={moving.copy?`Copy ${files(moving.items.length)}`:`Move ${files(moving.items.length)}`} action={moving.copy?"Copy here":"Move here"} from={tab==="files"?path:""}
      not={moving.copy?[]:moving.items.filter(i=>i.dir).map(i=>i.path)} same={moving.copy?undefined:moving.items.every(i=>parent(i.path)===parent(moving.items[0].path))?parent(moving.items[0].path):undefined}
      close={()=>setMoving(undefined)} done={moveTo} say={say}/>}
    {shared>0 && (ready ? <Folders title={shared===1?"Save 1 file to Drive":`Save ${shared} files to Drive`} action="Save here" from={path} not={[]} close={cancelShared} say={say}
      done={folder=>{tookShared();show("files",folder);call("driveShared",{folder}).catch(e=>say(e.message));}}/>
      : <Box title="Save to Drive" close={cancelShared}><p>{online && status ? "Choose a folder for Drive first." : "Waiting for your computer. The files can be saved once it is connected."}</p>
        <div className="answers"><button className="pill" onClick={cancelShared}>Cancel</button>{online && status && <button className="pill bright" onClick={()=>setChoosing(true)}>Choose a folder</button>}</div></Box>)}
    {choosing && <Computer now={status?.folder} close={()=>setChoosing(false)} say={say} done={s=>{setStatus(s);setChoosing(false);show("files","");void latest.current();}}/>}
    {box}
  </>;
}

function Bottom({title,lead,close,children}:{title:string;lead?:ReactNode;close:()=>void;children:ReactNode}) {
  return <div className="shade low" onClick={close}><section role="dialog" aria-label={title} onClick={e=>e.stopPropagation()}>
    <div className="line">{lead}<b className="title">{title}</b><button aria-label="Close" onClick={close}><IClose size={21}/></button></div>
    <div className="list">{children}</div>
  </section></div>;
}

type Run=<T>(doing:string, fn:()=>Promise<T>, done?:string)=>Promise<T|undefined>;
function TrashList({list,run,box}:{list?:Trashed[];run:Run;box:(b:ReactNode)=>void}) {
  if(!list)return <p className="muted wait">Opening…</p>;
  if(!list.length)return <div className="empty"><p>The trash is empty.</p></div>;
  const erase=(t?:Trashed)=>box(<Box title={t?"Delete forever?":"Empty the trash?"} close={()=>box(undefined)}>
    <p>{t?`“${t.item.name}”`:list.length===1?"1 item":`All ${list.length} items`} will be deleted from your computer. This can’t be undone.</p>
    <div className="answers"><button className="pill" onClick={()=>box(undefined)}>Cancel</button>
      <button className="pill danger" onClick={()=>{box(undefined);void run("Deleting…",()=>ask("erase",t?{ids:[t.id]}:{all:true}),"Deleted");}}>Delete forever</button></div></Box>);
  return <div className="rows">
    <div className="line"><small>Kept until you delete them</small><button className="pill" onClick={()=>erase()}>Empty trash</button></div>
    {list.map(t=><div className="file" key={t.id}>
      <div className="open"><span className="small"><KindIcon item={t.item}/></span><span className="words"><b>{t.item.name}</b><small>From {parent(t.path) || "Drive"} · {day(t.when)}</small></span></div>
      <button aria-label={"Restore "+t.item.name} onClick={()=>run("Restoring…",()=>ask("restore",{ids:[t.id]}),"Restored")}><IUndo size={20}/></button>
      <button aria-label={"Delete "+t.item.name+" forever"} onClick={()=>erase(t)}><ITrash size={19}/></button>
    </div>)}
  </div>;
}

function Storage({usage:u,open,show,choose}:{usage?:Usage;open:(i:Item)=>void;show:(t:Tab)=>void;choose:()=>void}) {
  if(!u)return <p className="muted wait">Adding everything up…</p>;
  const kinds=Object.entries(u.kinds).filter(([,n])=>n>0).sort((a,b)=>b[1]-a[1]), most=Math.max(1,kinds[0]?.[1] ?? 1,u.trash,u.earlier);
  const part=(name:string,n:number,go?:()=>void)=><button key={name} className="part" disabled={!go} onClick={go}><span>{name}</span><small>{room(n)}</small><progress max={most} value={n}/></button>;
  return <div className="usage">
    <h1>{room(u.used)}</h1><p>in Drive · {u.files===1?"1 file":u.files.toLocaleString()+" files"}</p>
    <progress max={u.total} value={u.total-u.free}/><small>{room(u.free)} free of {room(u.total)} on this disk</small>
    <h3>What takes up space</h3>
    {kinds.map(([k,n])=>part(kindNames[k] ?? k,n))}
    {u.trash>0 && part("Trash",u.trash,()=>show("trash"))}
    {u.earlier>0 && part("Earlier versions",u.earlier)}
    {!kinds.length && !u.trash && <p>Nothing yet.</p>}
    {!!u.largest?.length && <><h3>Largest files</h3>{u.largest.slice(0,10).map(i=><button className="row" key={i.path} onClick={()=>open(i)}><Small item={i}/><span>{i.name}<small>{room(i.size)} · {parent(i.path) || "Drive"}</small></span></button>)}</>}
    <h3>Folder on your computer</h3><p className="where">{u.folder}</p><button className="pill" onClick={choose}>Change folder</button>
  </div>;
}

function Info({info,close,revert}:{info:Details;close:()=>void;revert:(id:string)=>void}) {
  const line=(name:string,value:ReactNode)=><div className="fact"><small>{name}</small><span>{value}</span></div>;
  const full=(ms:number)=>new Date(ms).toLocaleString([],{dateStyle:"medium",timeStyle:"short"});
  return <Bottom title={info.name} lead={<Small item={info}/>} close={close}>
    {line("Size",info.dir?`${room(info.bytes)} · ${files(info.files)}${info.folders?` in ${info.folders+1} folders`:""}`:room(info.size))}
    {line("Changed",full(info.modified))}{!!info.created && line("Created",full(info.created))}{line("On your computer",info.location)}
    {!info.dir && <><h3>Earlier versions</h3>
      {!info.versions?.length ? <p className="muted">Each time this file is edited or replaced in Drive, the one before is kept here.</p>
        : info.versions.map(v=><div className="fact line" key={v.id}><span>{full(v.when)}<small>{room(v.size)}</small></span><button className="pill" onClick={()=>revert(v.id)}>Restore</button></div>)}</>}
  </Bottom>;
}

/** Picks a folder in Drive, to put something in. */
function Folders({title,action,from,not,same,close,done,say}:{title:string;action:string;from:string;not:string[];same?:string;close:()=>void;done:(path:string)=>void;say:(s:string)=>void}) {
  const [path,setPath]=useState(from);
  const [dirs,setDirs]=useState<Item[]>();
  const [naming,setNaming]=useState(false);
  const load=()=>{setDirs(undefined);ask<Item[]|null>("list",{path}).then(l=>setDirs(sorted((l ?? []).filter(i=>i.dir),{by:"name",down:false})),e=>{say(e.message);if(path)setPath("");});};
  useEffect(load,[path]);
  return <div className="viewer"><header>
      <button aria-label={path?"Up one folder":"Cancel"} onClick={()=>path?setPath(parent(path)):close()}>{path?<Left/>:<IClose size={22}/>}</button>
      <div className="heading"><b>{title}</b><small>{path?"Drive › "+path.replaceAll("/"," › "):"Drive"}</small></div>
      <button aria-label="New folder" onClick={()=>setNaming(true)}><IFolderPlus size={22}/></button></header>
    <div className="files"><div className="rows">
      {!dirs ? <p className="muted wait">Opening…</p> : !dirs.length ? <div className="empty"><p>No folders in here.</p></div> : dirs.map(d=><div className="file" key={d.path}>
        <button className="open" disabled={not.some(n=>inside(d.path,n))} onClick={()=>setPath(d.path)}><Small item={d}/><span className="words"><b>{d.name}</b></span></button></div>)}
    </div></div>
    <div className="answers foot"><button className="pill" onClick={close}>Cancel</button><button className="pill bright" disabled={!dirs || path===same} onClick={()=>done(path)}>{action}</button></div>
    {naming && <NameBox title="New folder" action="Create" close={()=>setNaming(false)} done={name=>{setNaming(false);ask<Item>("folder",{path,name}).then(i=>setPath(i.path),e=>say(e.message));}}/>}
  </div>;
}

/** Picks the folder on the computer that Drive uses. */
function Computer({now,close,done,say}:{now?:string;close:()=>void;done:(s:Status)=>void;say:(s:string)=>void}) {
  const [at,setAt]=useState<{path:string;parent:string;dirs:string[]|null}>();
  const [busy,setBusy]=useState(false);
  const go=(path:string)=>{setBusy(true);call<typeof at>("browse",{path}).then(setAt,e=>say(e.message)).finally(()=>setBusy(false));};
  useEffect(()=>go(""),[]);
  const name=(p:string)=>p.split(/[\\/]/).filter(Boolean).pop() || p;
  return <div className="viewer"><header>
      <button aria-label={at?.path?"Up one folder":"Cancel"} onClick={()=>at?.path?go(at.parent):close()}>{at?.path?<Left/>:<IClose size={22}/>}</button>
      <div className="heading"><b>Folder for Drive</b><small>{at?.path || "This computer"}</small></div></header>
    {now && <p className="muted note">Drive uses {now} now. Its files stay there if you choose another folder.</p>}
    <div className="files"><div className="rows">{!at ? <p className="muted wait">Opening…</p> : (at.dirs ?? []).map(d=><div className="file" key={d}>
      <button className="open" disabled={busy} onClick={()=>go(d)}><span className="small"><IFolder size={22}/></span><span className="words"><b>{name(d)}</b></span></button></div>)}
      {at && !at.dirs?.length && <div className="empty"><p>No folders in here.</p></div>}</div></div>
    <div className="answers foot"><button className="pill" onClick={close}>Cancel</button><button className="pill bright" disabled={busy || !at?.path} onClick={()=>{
      setBusy(true);ask<Status>("choose",{path:at!.path}).then(done,e=>say(e.message)).finally(()=>setBusy(false));
    }}>Use this folder</button></div>
  </div>;
}
