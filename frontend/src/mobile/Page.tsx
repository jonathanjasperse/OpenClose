// Opens a web page of a project, which the phone then runs itself. The page is
// in a view of its own that Android lays over the room left for it here
// (ProjectPage.java), and its connections go to the computer (phone_pages.go).
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { IClose, IFolder, IGlobe, IRedo, IWarn } from "../components/Icons";
import { call } from "./bridge";
import { Box } from "./parts";

const Corners=()=><svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round"><path d="M4 9V4h5M15 4h5v5M20 15v5h-5M9 20H4v-5"/></svg>;

export interface SitePage {id:string;title:string;detail:string;port:number;path:string;mine:boolean}
export interface PageNews {loading?:boolean;title?:string;path?:string;problem?:string}

/** Lists what can be opened, and opens it right away when there is no choice,
 *  or when a link already made it. */
export function PickPage({chat,folders,link,close,open}:{chat:string;folders:string[];link?:string;close:()=>void;open:(p:SitePage)=>void}) {
  const [pages,setPages]=useState<SitePage[]>();
  const [problem,setProblem]=useState("");
  useEffect(()=>{
    let on=true;
    call<SitePage[]>("pages",{id:chat,folders}).then(list=>{
      if(!on)return;
      const to=link?new URL(link):undefined,there=to && list.find(p=>p.id==="p"+(to.port || "80"));
      if(to && there){open({...there,path:to.pathname+to.search+to.hash});return;}
      const mine=list.filter(p=>p.mine);
      if(!link && mine.length===1)open(mine[0]);else setPages(list);
    },e=>on && setProblem((e as Error).message));
    return ()=>{on=false;};
  },[]);
  const row=(p:SitePage)=><button className="row" key={p.id+p.path} onClick={()=>open(p)}>
    {p.id[0]==="f"?<IFolder/>:<IGlobe size={20}/>}<span>{p.title || p.detail}<small>{p.detail}</small></span></button>;
  const mine=pages?.filter(p=>p.mine) ?? [],others=pages?.filter(p=>!p.mine) ?? [];
  return <Box title="Open a page" close={close}>
    <div className="page-list">
      {link && pages && <p>Nothing is running at {new URL(link).host} on your computer now.</p>}
      {problem?<p>{problem}</p>:!pages?<p className="muted">Looking for pages on your computer…</p>:<>
        {mine.map(row)}
        {!mine.length && <p>This project has no page to open yet. If it needs a server, run its start command or ask the AI to start it, then try again.</p>}
        {others.length>0 && <h3>Also running on your computer</h3>}{others.map(row)}
      </>}
    </div>
    <div className="answers"><button className="pill" onClick={close}>Close</button></div>
  </Box>;
}

export function PageView({page,news,full,setFull,close}:{page:SitePage;news:PageNews;full:boolean;setFull:(on:boolean)=>void;close:()=>void}) {
  const room=useRef<HTMLDivElement>(null);
  const [problem,setProblem]=useState("");
  const [ready,setReady]=useState(false);
  const place=()=>{
    const r=room.current?.getBoundingClientRect();
    if(r)void call("pagePlace",{x:r.x,y:r.y,width:r.width,height:r.height});
  };
  useEffect(()=>{
    let on=true;
    call("pageOpen",{id:page.id,port:page.port,path:page.path}).then(()=>{if(on)setReady(true);},e=>on && setProblem((e as Error).message));
    return ()=>{on=false;void call("pageClose");};
  },[page]);
  useLayoutEffect(()=>{
    if(!ready)return;
    place();
    const seen=new ResizeObserver(place);
    seen.observe(room.current!);
    return ()=>seen.disconnect();
  },[ready,full]);
  useEffect(()=>{
    if(!full)return;
    void call("fullscreen",{on:true,turn:false});
    return ()=>void call("fullscreen",{on:false});
  },[full]);
  const wrong=problem || news.problem;
  return <section className={full?"page-view full":"page-view"} aria-label="Project page">
    {!full && <div className="line">
      <button aria-label="Close the page" onClick={close}><IClose size={23}/></button>
      <span><b>{news.title || page.title || page.detail}</b><small>{news.loading?"Loading…":page.id[0]==="f"?page.detail:"localhost:"+page.port+(news.path ?? page.path)}</small></span>
      <button aria-label="Load the page again" disabled={!ready} onClick={()=>call("pageReload")}><IRedo size={20}/></button>
      <button aria-label="Full screen" disabled={!ready || !!wrong} onClick={()=>setFull(true)}><Corners/></button>
    </div>}
    <div className="page-room" ref={room}>
      {wrong && <div className="empty"><IWarn size={26}/><p>{wrong}</p>{ready && <button className="pill" onClick={()=>call("pageReload")}>Try again</button>}</div>}
    </div>
  </section>;
}
