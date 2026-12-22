// The computer's screen, live. Touches zoom and move the picture. When the
// computer allows it they also use its mouse and keyboard: a tap clicks, a
// hold right clicks, holding and moving drags, a swipe turns the wheel, and
// two fingers still zoom and move the picture.
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { call } from "./bridge";
import { named, sender, typed, type Act, type At, type Mod } from "./control";

interface Display { id:number; width:number; height:number; main:boolean }
interface Spot { x:number; y:number; scale:number }
const whole: Spot={x:0,y:0,scale:1};
const sizes=[960,1440,1920,2560,3840];
export function Keyboard() {
  return <svg width="25" height="25" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round">
    <rect x="1.5" y="5" width="21" height="14" rx="3"/><path d="M5 9h.2m3.3 0h.2m3.3 0h.2m3.3 0h.2m3.3 0h.2M5 12h.2m3.3 0h.2m3.3 0h.2m3.3 0h.2m3.3 0h.2M8 15h8"/>
  </svg>;
}
const pause=(ms:number)=>new Promise(r=>setTimeout(r,ms));

/** Keeps the picture covering the view, or centred when it is smaller. */
export function hold(s:Spot, view:{w:number;h:number}, pic:{w:number;h:number}): Spot {
  const scale=Math.max(1,Math.min(6,s.scale));
  const edge=(at:number,room:number,size:number)=>size<=room ? (room-size)/2 : Math.min(0,Math.max(room-size,at));
  return {scale, x:edge(s.x,view.w,pic.w*scale), y:edge(s.y,view.h,pic.h*scale)};
}
/** Zooms by a factor while the point under the fingers stays put. */
export const zoomAt=(s:Spot, by:number, px:number, py:number): Spot => {
  const scale=Math.max(1,Math.min(6,s.scale*by)), k=scale/s.scale;
  return {scale, x:px-(px-s.x)*k, y:py-(py-s.y)*k};
};

/** Where a touch is on the picture, from 0 to 1, and whether it is on it. */
export function touched(p:{x:number;y:number}, s:Spot, pic:{w:number;h:number}) {
  const x=(p.x-s.x)/(pic.w*s.scale), y=(p.y-s.y)/(pic.h*s.scale), keep=(n:number)=>Math.max(0,Math.min(1,n));
  return {x:keep(x),y:keep(y),inside:x>=0 && x<=1 && y>=0 && y<=1};
}

// Blanks that give the phone's keyboard something to delete.
const blank=" ".repeat(60);
const row: [string,string,string?][]=[["Escape","Esc"],["Tab","Tab"],["Control","Ctrl"],["Alt","Alt"],["Shift","Shift"],["Meta","Win"],
  ["ArrowLeft","←","Left"],["ArrowUp","↑","Up"],["ArrowDown","↓","Down"],["ArrowRight","→","Right"],["Delete","Del"],["Home","Home"],["End","End"],["PageUp","PgUp"],["PageDown","PgDn"]];
const sticky=new Set(["Control","Alt","Shift","Meta"]);
let explained=false;

export function Screen({online,full,setFull,control,setControl,say}:{online:boolean;full:boolean;setFull:(on:boolean)=>void;
  /** Touches use the computer. */
  control:boolean;setControl:(on:boolean)=>void;say:(hint:string)=>void}) {
  const [displays,setDisplays]=useState<Display[]>([]);
  const [display,setDisplay]=useState(0);
  const [problem,setProblem]=useState("");
  const [seen,setSeen]=useState(false);
  const [size,setSize]=useState({w:0,h:0});       // of the view
  const [shape,setShape]=useState(16/10);          // of the display
  const [spot,setSpot]=useState(whole);
  const [awake,setAwake]=useState(!document.hidden);
  const box=useRef<HTMLDivElement>(null);
  const canvas=useRef<HTMLCanvasElement>(null);
  const want=useRef(1440);
  const [allowed,setAllowed]=useState(false);      // by the switch on the computer
  const [look,setLook]=useState(false);            // the user would rather only look
  const [typing,setTyping]=useState(false);
  const [mods,setMods]=useState<Mod[]>([]);
  const [ring,setRing]=useState({n:0,x:0,y:0,kind:""});
  const field=useRef<HTMLTextAreaElement>(null);
  const text=useRef(blank);
  const last=useRef({x:.5,y:.5});                  // where it was clicked

  // The picture keeps its size while the phone's keyboard covers part of it.
  const room=useRef(size);
  if(!typing || size.w!==room.current.w)room.current=size;
  const fit=room.current;
  const pic=fit.w/fit.h>shape ? {w:fit.h*shape,h:fit.h} : {w:fit.w,h:fit.w/shape};
  const at=hold(spot,size,pic);
  const now=useRef({at,size,pic});now.current={at,size,pic};
  const need=pic.w*at.scale*window.devicePixelRatio;
  want.current=sizes.find(s=>s>=need*.9) ?? sizes[sizes.length-1];

  useLayoutEffect(()=>{
    const measure=()=>{const b=box.current!.getBoundingClientRect();setSize({w:b.width,h:b.height});};
    measure();
    const o=new ResizeObserver(measure);o.observe(box.current!);return ()=>o.disconnect();
  },[]);
  useEffect(()=>{
    const change=()=>setAwake(!document.hidden);
    document.addEventListener("visibilitychange",change);
    return ()=>document.removeEventListener("visibilitychange",change);
  },[]);
  // Turning the phone or changing display starts from the whole picture.
  useEffect(()=>setSpot(whole),[full,display]);

  const using=allowed && !look && online && seen && !problem;
  useEffect(()=>{setControl(using);if(!using)field.current?.blur();},[using]);
  useEffect(()=>()=>setControl(false),[]);
  useEffect(()=>{
    if(!using || explained)return;
    explained=true;say("Tap to click, hold for a right click, hold and move to drag, swipe to scroll. Two fingers zoom.");
  },[using]);
  const act=useMemo(()=>sender(acts=>call("control",{acts}),say),[]);
  const take=()=>{const m=mods;if(m.length)setMods([]);return m;};
  // What was clicked stays in sight above the keyboard.
  useEffect(()=>{
    if(!typing)return;
    const {size,pic}=now.current;
    setSpot(s=>{const {scale}=hold(s,size,pic);return hold({scale,x:size.w/2-last.current.x*pic.w*scale,y:size.h/2-last.current.y*pic.h*scale},size,pic);});
  },[typing,size]);
  // Putting the phone's keyboard away ends typing.
  useEffect(()=>{
    let tall=window.innerHeight, wide=window.innerWidth;
    const change=()=>{
      if(window.innerWidth===wide && window.innerHeight-tall>100)field.current?.blur();
      tall=window.innerHeight;wide=window.innerWidth;
    };
    window.addEventListener("resize",change);return ()=>window.removeEventListener("resize",change);
  },[]);

  useEffect(()=>{
    if(!online || !awake)return;
    let on=true;
    const stop=new AbortController();
    (async()=>{
      let last="0", width=0, listed=false;
      while(on) {
        try {
          if(!listed){
            const list=await call<Display[]>("screens");
            if(!on)return;
            setDisplays(list);listed=true;
            if(!list.some(d=>d.id===display)){setDisplay(0);}
          }
          if(width!==want.current){width=want.current;last="0";}
          const r=await fetch(`/screen/${display}?w=${width}&after=${last}`,{signal:stop.signal});
          if(!r.ok)throw new Error(await r.text());
          const image=await createImageBitmap(await r.blob());
          if(!on){image.close();return;}
          last=r.headers.get("X-Picture") || "0";
          setAllowed(r.headers.get("X-Control")==="1");
          const c=canvas.current!;
          if(c.width!==image.width || c.height!==image.height){c.width=image.width;c.height=image.height;setShape(image.width/image.height);}
          c.getContext("2d",{alpha:false})!.drawImage(image,0,0);
          image.close();
          setSeen(true);setProblem("");
        } catch(e) {
          if(!on)return;
          listed=false;
          setProblem((e as Error).message || "The picture stopped. Trying again.");
          await pause(3000);
        }
      }
    })();
    return ()=>{on=false;stop.abort();};
  },[online,awake,display]);

  // Without control, one finger moves a zoomed picture and a double tap zooms
  // in on a spot and back out.
  const fingers=useRef(new Map<number,{x:number;y:number}>());
  const tap=useRef({t:0,x:0,y:0});
  const touch=useRef({moved:false,many:false,held:false,drag:false,from:{x:0,y:0},at:{x:0,y:0},dx:0,dy:0,hold:0,beat:0});
  const place=(e:React.PointerEvent)=>{const b=box.current!.getBoundingClientRect();return {x:e.clientX-b.left,y:e.clientY-b.top};};
  const move=useCallback((change:(s:Spot)=>Spot)=>setSpot(s=>{
    const {size,pic}=now.current;return hold(change(hold(s,size,pic)),size,pic);
  }),[]);
  const spotted=(p:{x:number;y:number})=>touched(p,now.current.at,now.current.pic);
  const on=(p:{x:number;y:number}): At=>{const {x,y}=spotted(p);return {on:display,x,y};};
  const show=(p:{x:number;y:number},kind:string)=>setRing(r=>({n:r.n+1,...p,kind}));
  const drop=()=>{
    const t=touch.current;
    clearTimeout(t.hold);clearInterval(t.beat);
    if(t.drag){t.drag=false;act({do:"up",...on(t.at)});}
  };
  useEffect(()=>()=>{clearTimeout(touch.current.hold);clearInterval(touch.current.beat);},[]);
  const down=(e:React.PointerEvent)=>{
    e.currentTarget.setPointerCapture(e.pointerId);
    const p=place(e), t=touch.current;
    fingers.current.set(e.pointerId,p);
    if(fingers.current.size>1){drop();t.moved=t.many=true;return;}
    clearTimeout(t.hold);
    Object.assign(t,{moved:false,many:false,held:false,from:p,at:p,dx:0,dy:0});
    if(using && spotted(p).inside)t.hold=window.setTimeout(()=>{t.held=true;show(p,"held");},420);
  };
  const drag=(e:React.PointerEvent)=>{
    const f=fingers.current, was=f.get(e.pointerId), t=touch.current;
    if(!was)return;
    const p=place(e), other=[...f].find(([id])=>id!==e.pointerId)?.[1];
    if(!other && !t.moved && Math.hypot(p.x-was.x,p.y-was.y)<8)return;
    const first=!t.moved;
    t.moved=true;
    f.set(e.pointerId,p);
    if(other) {
      const by=Math.hypot(p.x-other.x,p.y-other.y)/Math.max(1,Math.hypot(was.x-other.x,was.y-other.y));
      const mx=(p.x+other.x)/2, my=(p.y+other.y)/2;
      move(s=>zoomAt({...s,x:s.x+(p.x-was.x)/2,y:s.y+(p.y-was.y)/2},by,mx,my));
      return;
    }
    if(!using || t.many){move(s=>({...s,x:s.x+p.x-was.x,y:s.y+p.y-was.y}));return;}
    if(first){
      clearTimeout(t.hold);
      if(t.held){
        t.drag=true;act({do:"down",...on(t.from)});
        // The computer lets go when it hears nothing, so a still finger says so.
        t.beat=window.setInterval(()=>act({do:"move",...on(t.at)}),1500);
      }
    }
    t.at=p;
    if(t.drag){act({do:"move",...on(p)});return;}
    if(!spotted(t.from).inside)return;
    // A notch of the wheel is about 100 pixels, so the page follows the finger.
    const {at,pic}=now.current;
    const notch=Math.max(14,Math.min(60,100*pic.w*at.scale/(displays.find(d=>d.id===display)?.width || 1920)));
    if(Math.abs(p.x-t.from.x)>Math.abs(p.y-t.from.y))t.dx+=was.x-p.x;else t.dy+=was.y-p.y;
    const dx=Math.trunc(t.dx/notch), dy=Math.trunc(t.dy/notch);
    if(dx || dy){t.dx-=dx*notch;t.dy-=dy*notch;act({do:"scroll",...on(t.from),dx,dy});}
  };
  const up=(e:React.PointerEvent)=>{
    const p=fingers.current.get(e.pointerId), t=touch.current, l=tap.current;
    fingers.current.delete(e.pointerId);
    if(!p)return;
    drop();
    if(t.moved || e.type==="pointercancel")return;
    const time=Date.now(), again=time-l.t<320 && Math.hypot(p.x-l.x,p.y-l.y)<(using?24:40);
    if(using) {
      if(!spotted(p).inside)return;
      // Windows wants both clicks of a double click on the same spot, and
      // fingers are never that exact.
      const q=again && !t.held ? {x:l.x,y:l.y} : p, m=take();
      Object.assign(l,{t:t.held?0:time,x:q.x,y:q.y});
      last.current=spotted(q);
      act({do:"click",...on(q),...(t.held?{right:true}:{}),...(m.length?{mods:m}:{})});
      if(!t.held)show(q,"tap");
      return;
    }
    if(again) {
      l.t=0;
      if(now.current.at.scale>1.05)setSpot(whole);else move(s=>zoomAt(s,2.6,p.x,p.y));
    } else Object.assign(l,{t:time,x:p.x,y:p.y});
  };

  // Typing. The text goes into a field nobody sees, and its changes are sent.
  const refill=(f:HTMLTextAreaElement)=>{f.value=text.current=blank;f.setSelectionRange(blank.length,blank.length);};
  const changed=(e:React.FormEvent<HTMLTextAreaElement>)=>{
    const f=e.currentTarget, acts=typed(text.current,f.value,mods);
    text.current=f.value;
    if(acts.some((a:Act)=>a.do==="key" && a.mods))take();
    if(acts.length)act(...acts);
    if(!(e.nativeEvent as InputEvent).isComposing && (f.value.length<20 || f.value.length>400 || f.value.includes("\n")))refill(f);
  };
  const press=(key:string,extra:Mod[]=[])=>{const m=[...new Set([...take(),...extra])];act({do:"key",key,...(m.length?{mods:m}:{})});};
  const keyed=(e:React.KeyboardEvent)=>{
    if(e.nativeEvent.isComposing || e.keyCode===229 || e.getModifierState("AltGraph"))return;
    const held: Mod[]=[...(e.ctrlKey?["Control"] as Mod[]:[]),...(e.altKey?["Alt"] as Mod[]:[]),...(e.metaKey?["Meta"] as Mod[]:[])];
    if(!named.has(e.key) && !(held.length && e.key.length===1))return;
    e.preventDefault();
    press(e.key,e.shiftKey?[...held,"Shift"]:held);
  };
  const strip=(key:string)=>{
    if(!sticky.has(key)){press(key);return;}
    const m=key as Mod;
    // Win opens the Start menu by itself, so a second tap on it presses it.
    if(m==="Meta" && mods.includes(m)){setMods([]);act({do:"key",key:m,...(mods.length>1?{mods:mods.filter(k=>k!==m)}:{})});return;}
    setMods(mods.includes(m)?mods.filter(k=>k!==m):[...mods,m]);
  };

  const waiting=!online ? "Connect to your computer to see its screen." : problem || (seen?"":"Opening your computer’s screen…");
  // Buttons here must not take the typing away from the field.
  return <section className={typing?"screen typing":"screen"} onMouseDown={e=>e.preventDefault()}>
    <div className="desk" ref={box} role="img" aria-label="Your computer’s screen" onPointerDown={down} onPointerMove={drag} onPointerUp={up} onPointerCancel={up}>
      <canvas ref={canvas} hidden={!seen} className={waiting?"old":""} width={16} height={10}
        style={{width:pic.w,height:pic.h,transform:`translate(${at.x}px,${at.y}px) scale(${at.scale})`}}/>
      {using && ring.n>0 && <span key={ring.n} className={"ring "+ring.kind} style={{left:ring.x,top:ring.y}}/>}
      {waiting && <p role="status">{waiting}</p>}
    </div>
    {/* Leaving the app only pauses the field, so onBlur lets go of it, or it
        would start typing again by itself on the way back. */}
    <textarea ref={field} className="unseen" aria-label="Type on your computer" tabIndex={-1} defaultValue={blank} rows={1}
      autoComplete="off" autoCorrect="off" autoCapitalize="off" spellCheck={false}
      onFocus={e=>{refill(e.currentTarget);setTyping(true);}} onBlur={e=>{e.currentTarget.blur();setTyping(false);setMods([]);}} onInput={changed} onKeyDown={keyed}/>
    {typing && <div className="desk-keys" role="group" aria-label="Computer keys">
      {row.map(([key,label,name])=><button key={key} aria-label={name} aria-pressed={sticky.has(key)?mods.includes(key as Mod):undefined} onClick={()=>strip(key)}>{label}</button>)}
    </div>}
    <div className="desk-bar">
      {displays.length>1 && <div className="modes" role="group" aria-label="Display">
        {displays.map((d,i)=><button key={d.id} aria-pressed={display===d.id} aria-label={"Display "+(i+1)} onClick={()=>{setDisplay(d.id);}}>{i+1}</button>)}
      </div>}
      {allowed && <button className="hand" aria-label="Control the computer" aria-pressed={!look} onClick={()=>setLook(!look)}>
        <svg width="21" height="21" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinejoin="round"><path d="m5 3 14 8.2-6.2 1.6L9.6 19Z"/></svg></button>}
      {using && <button aria-label="Keyboard" aria-pressed={typing} onClick={()=>{if(typing)field.current!.blur();else field.current!.focus();}}><Keyboard/></button>}
      <span>{using?"":"Pinch or double tap to zoom"}</span>
      <button className="pill" aria-label={full?"Exit full screen":"Full screen"} onClick={()=>setFull(!full)}>{full?"Exit":"Full screen"}</button>
    </div>
  </section>;
}
