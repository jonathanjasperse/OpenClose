// Runs a command from a coding reply on the computer, and shows what it prints.
// Nothing can be typed into it from here. The computer checks that the command
// is in the reply (phone_run.go).
import { useEffect, useRef, useState } from "react";
import { Terminal, type IBufferCell } from "@xterm/xterm";
import { ICheck, IClose, ICopy, IStop } from "../components/Icons";
import { DARK, LIGHT } from "../lib/termtheme";
import { isLight, onTheme } from "../lib/theme";
import type { Project } from "../lib/types";
import { call, type RunState } from "./bridge";
import { Box } from "./parts";

export interface ToRun { chat:string; message:string; commands:string[]; project:string; replace:boolean }

const says:Record<RunState,string>={starting:"Starting",running:"Running",done:"Finished",stopped:"Stopped"};
export const going=(s?:RunState)=>s==="starting" || s==="running";
export const runLine=(r:{command:string;state:RunState})=>says[r.state]+" · "+r.command.split("\n").join(" && ");

/** Asks before a command runs, because nothing can take it back. */
export function AskRun({commands,projects,other,close,run}:{commands:string[];projects:Project[];other?:string;close:()=>void;run:(project:string)=>void}) {
  const [project,setProject]=useState(projects[0].id);
  return <Box title="Run on your computer?" close={close}>
    <pre className="to-run"><code>{commands.join("\n")}</code></pre>
    {projects.length>1 ? <label className="run-in">In the folder
      <select value={project} onChange={e=>setProject(e.target.value)}>{projects.map(p=><option key={p.id} value={p.id}>{p.name}</option>)}</select>
    </label> : <p>It runs in the folder <b>{projects[0].name}</b>.</p>}
    <p>It can do whatever you can do there, and Undo doesn’t cover it.</p>
    {other && <p>This stops the command that is still running: <b>{other}</b></p>}
    <div className="answers"><button className="pill" onClick={close}>Cancel</button>
      <button className="pill bright" onClick={()=>run(project)}>{other?"Stop it and run":"Run"}</button></div>
  </Box>;
}

interface Output {run:string;text:string;from:number;next:number;state:RunState;problem:string;command:string;cols:number;rows:number}

// The colours that programs name by number, where the look has none of its own.
const plain=["#2e3436","#cc0000","#4e9a06","#c4a000","#3465a4","#75507b","#06989a","#d3d7cf","#555753","#ef2929","#8ae234","#fce94f","#729fcf","#ad7fa8","#34e2e2","#eeeeec"];
const named=["black","red","green","yellow","blue","magenta","cyan","white","brightBlack","brightRed","brightGreen","brightYellow","brightBlue","brightMagenta","brightCyan","brightWhite"];
function colour(c:IBufferCell,light:boolean):string {
  const n=c.getFgColor();
  if(c.isFgPalette() && n<16)return (light?LIGHT:DARK as Record<string,string>)[named[n] as keyof typeof LIGHT] ?? plain[n];
  // Other colours are chosen for a dark terminal.
  if(light || c.isFgDefault())return "";
  if(c.isFgRGB())return "#"+n.toString(16).padStart(6,"0");
  if(n>231)return `rgb(${Array(3).fill(8+(n-232)*10)})`;
  const step=(v:number)=>v?55+v*40:0,k=n-16;
  return `rgb(${step(Math.floor(k/36))},${step(Math.floor(k/6)%6)},${step(k%6)})`;
}

/** Draws what is in the terminal as ordinary text. Its own way of drawing adds
 *  styles to the page, which the phone app doesn't allow. */
function draw(t:Terminal,into:HTMLElement) {
  const b=t.buffer.active,all=document.createDocumentFragment(),light=isLight();
  let line:HTMLElement|undefined,cell:IBufferCell|undefined,empty:Node[]=[];
  for(let y=0;y<b.length;y++) {
    const l=b.getLine(y)!;
    if(!line || !l.isWrapped){line=document.createElement("div");empty.push(line);}
    const end=b.getLine(y+1)?.isWrapped?t.cols:l.translateToString(true).length && t.cols;
    let text="",look="";
    const put=()=>{
      if(!text)return;
      const s=document.createElement("span");
      s.textContent=text;s.style.color=look;line!.append(s);text="";
    };
    for(let x=0;x<end;x++) {
      cell=l.getCell(x,cell);
      if(!cell || !cell.getWidth())continue; // the second half of a wide one
      const c=colour(cell,light),chars=cell.getChars() || " ";
      if(c!==look && chars!==" "){put();look=c;}
      text+=chars;
    }
    if(!b.getLine(y+1)?.isWrapped)text=text.trimEnd();
    put();
    if(line.firstChild){all.append(...empty);empty=[];} // empty lines at the end are left out
  }
  into.replaceChildren(all);
}

/** What a command prints. `start` is one to run first. */
export function RunOutput({chat,start,windows,close}:{chat:string;start?:ToRun;windows:boolean;close:()=>void}) {
  const box=useRef<HTMLDivElement>(null);
  const [now,setNow]=useState<{command:string;state:RunState}>({command:start?.commands.join("\n") ?? "",state:"starting"});
  const [problem,setProblem]=useState("");
  const [ending,setEnding]=useState(false);
  const [copied,setCopied]=useState(false);
  useEffect(()=>{
    const el=box.current!;
    // As many letters as fit beside each other.
    const probe=document.createElement("span");
    probe.textContent="0".repeat(50);el.append(probe);
    const cols=Math.max(20,Math.floor(el.clientWidth/(probe.offsetWidth/50))),rows=Math.max(10,Math.floor(el.clientHeight/probe.offsetHeight));
    probe.remove();
    const t=new Terminal({cols,rows,scrollback:2000,...(windows && {windowsPty:{backend:"conpty" as const}})});
    const dressed=onTheme(()=>draw(t,el));
    let on=true;
    const wait=(ms:number)=>new Promise(r=>setTimeout(r,ms));
    (async()=>{
      if(start) {
        const {chat:id,...what}=start;
        try {await call("run",{id,...what,cols,rows});}
        catch(e) {setProblem((e as Error).message);setNow(n=>({...n,state:"stopped"}));return;}
      }
      for(let after=0,run="";on;) {
        let state:RunState="running";
        try {
          const o=await call<Output>("output",{id:chat,after});
          if(!on)return;
          if(run && o.run!==run){run="";after=0;continue;} // another one was started
          if(!run || o.from!==after){t.reset();t.resize(o.cols,o.rows);}
          run=o.run;after=o.next;state=o.state;
          if(o.text) {
            await new Promise<void>(r=>t.write(o.text,r));
            const end=el.scrollHeight-el.clientHeight-el.scrollTop<40;
            draw(t,el);
            if(end)el.scrollTop=el.scrollHeight;
          }
          setNow(n=>n.state===o.state && n.command===o.command?n:{command:o.command,state});setProblem(o.problem);
        } catch(e) {
          if(!on)return;
          setProblem((e as Error).message);await wait(1500);
        }
        await wait(document.hidden?3000:going(state)?350:1200);
      }
    })();
    return ()=>{on=false;dressed();t.dispose();};
  },[]);
  async function stop(){
    setEnding(true);
    try {await call("endrun",{id:chat});}
    catch(e) {setProblem((e as Error).message);setEnding(false);}
  }
  const copy=()=>navigator.clipboard.writeText([...box.current!.children].map(l=>l.textContent).join("\n").trim())
    .then(()=>{setCopied(true);setTimeout(()=>setCopied(false),1400);});
  return <section className="run-output" aria-label="Output of the command">
    <div className="line"><h2>{now.command.split("\n").join(" && ")}</h2>
      <button aria-label="Close" onClick={close}><IClose size={23}/></button></div>
    <div className="run-screen" ref={box}/>
    {problem && <p className="feedback">{problem}</p>}
    <div className="line"><span role="status">{ending && now.state==="running"?"Stopping…":says[now.state]}</span>
      <button className="pill" onClick={copy}>{copied?<ICheck size={16}/>:<ICopy size={16}/>}{copied?"Copied":"Copy"}</button>
      {going(now.state) && <button className="pill bright" disabled={ending} onClick={stop}><IStop size={14}/>Stop</button>}</div>
  </section>;
}
