// Scans paper with the phone's camera: photos whose corners the user sets,
// saved to Drive as one PDF. Android pulls the pages straight.
import { useRef, useState } from "react";
import { ICamera, IRotate, ITrash } from "../components/Icons";
import { call } from "./bridge";
import { Left } from "./parts";

export interface Shot { id:string; w:number; h:number }
interface Paper extends Shot { corners:number[]; turn:number }
const whole=[.06,.05,.94,.05,.94,.95,.06,.95];
const fresh=(s:Shot):Paper=>({...s,corners:whole,turn:0});

export function Scan({first,folder,close,say}:{first:Shot;folder:string;close:()=>void;say:(s:string)=>void}) {
  const [pages,setPages]=useState<Paper[]>([fresh(first)]);
  const [at,setAt]=useState(0);
  const [clean,setClean]=useState(true);
  const [name,setName]=useState(()=>"Scan "+new Date().toLocaleDateString("en-CA"));
  const [busy,setBusy]=useState("");
  const picture=useRef<HTMLDivElement>(null);
  const corner=useRef(-1);
  const page=pages[at];
  const patch=(p:Partial<Paper>)=>setPages(all=>all.map((x,i)=>i===at?{...x,...p}:x));
  async function more() {
    setBusy("Opening the camera…");
    try {
      const s=await call<Shot|false>("driveCamera");
      if(s){setAt(pages.length);setPages([...pages,fresh(s)]);}
    } catch(e) { say((e as Error).message); }
    finally { setBusy(""); }
  }
  async function save() {
    setBusy("Making the PDF…");
    try {
      await call("driveSendScan",{pages:pages.map(({id,corners,turn})=>({id,corners,turn,clean})),name:(name.trim() || "Scan")+".pdf",folder});
      close();
    } catch(e) { say((e as Error).message);setBusy(""); }
  }
  const move=(e:React.PointerEvent)=>{
    const i=corner.current;
    if(i<0)return;
    const b=picture.current!.getBoundingClientRect(), in_=(n:number)=>Math.max(0,Math.min(1,n));
    const c=page.corners.slice();c[i*2]=in_((e.clientX-b.left)/b.width);c[i*2+1]=in_((e.clientY-b.top)/b.height);
    patch({corners:c});
  };
  const points=[0,1,2,3].map(i=>page.corners[i*2]*100+","+page.corners[i*2+1]*100).join(" ");
  return <div className="viewer">
    <header><button aria-label="Back" disabled={!!busy} onClick={close}><Left/></button>
      <div className="heading"><b>Scan</b><small>{busy || "Drag the dots to the corners of the page"}</small></div>
      <button className="pill bright" disabled={!!busy} onClick={save}>Save</button></header>
    <div className="scan-page"><div ref={picture} style={{aspectRatio:`${page.w}/${page.h}`,["--wide" as string]:page.w/page.h}} onPointerMove={move}
      onPointerUp={()=>{corner.current=-1;}} onPointerCancel={()=>{corner.current=-1;}}>
      <img src={"/drive/scan?id="+page.id} alt={"Page "+(at+1)} draggable={false}/>
      <svg viewBox="0 0 100 100" preserveAspectRatio="none"><polygon points={points}/></svg>
      {[0,1,2,3].map(i=><button key={i} aria-label={"Corner "+(i+1)} className="corner-dot" style={{left:page.corners[i*2]*100+"%",top:page.corners[i*2+1]*100+"%"}}
        onPointerDown={e=>{corner.current=i;e.currentTarget.parentElement!.setPointerCapture(e.pointerId);}}/>)}
    </div></div>
    <div className="scan-tools">
      <input aria-label="Name of the PDF" value={name} onChange={e=>setName(e.target.value)}/>
      <div className="line">
        <button aria-pressed={clean} className="pill" onClick={()=>setClean(!clean)}>White paper</button>
        <button aria-label="Turn page" onClick={()=>patch({turn:(page.turn+1)%4})}><IRotate size={21}/>{page.turn>0 && <small>{page.turn*90}°</small>}</button>
        <button aria-label="Remove page" disabled={pages.length<2} onClick={()=>{setPages(pages.filter((_,i)=>i!==at));setAt(Math.max(0,at-1));}}><ITrash size={20}/></button>
        <button className="pill" disabled={!!busy} onClick={more}><ICamera size={18}/>Add page</button>
      </div>
      {pages.length>1 && <div className="desk-keys">{pages.map((p,i)=><button key={p.id} aria-pressed={i===at} onClick={()=>setAt(i)}>{i+1}</button>)}</div>}
    </div>
  </div>;
}
