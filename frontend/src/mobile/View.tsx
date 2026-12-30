// Opens a file from Drive: pictures, PDFs, videos and sound here, and
// everything that is made of words or cells in Doc.
import { useEffect, useLayoutEffect, useMemo, useRef, useState, type MutableRefObject, type ReactNode } from "react";
import { IMax, IMore, IShare } from "../components/Icons";
import { call } from "./bridge";
import { day, fileURL, pictureURL, room, smallURL, type Item } from "./files";
import { Coming, KindIcon, Left, Nothing } from "./parts";
import { Doc } from "./Doc";
import { Picture } from "./Picture";

export type Back=MutableRefObject<(()=>boolean)|undefined>;
export interface Viewing {
  item:Item; online:boolean; close:()=>void; menu:(i:Item)=>void; say:(s:string)=>void;
  /** Handles the phone's back button, when there is something to go back from. */
  back:Back;
  /** The file was saved, so lists that show it are out of date. */
  saved:(i:Item)=>void;
  open:(i:Item)=>void;
}

export function Frame({v,note,children,tools}:{v:Viewing;note?:string;children:ReactNode;tools?:ReactNode}) {
  const {item}=v;
  return <div className="viewer">
    <header>
      <button aria-label="Back" onClick={()=>{if(!v.back.current?.())v.close();}}><Left/></button>
      <div className="heading"><b>{item.name}</b><small>{note ?? `${day(item.modified)} · ${room(item.size)}`}</small></div>
      {tools}
      <button aria-label="More" onClick={()=>v.menu(item)}><IMore size={21}/></button>
    </header>
    {children}
  </div>;
}

const share=(v:Viewing)=><button aria-label="Share" onClick={()=>{call("driveSend",{items:[v.item]}).catch(e=>v.say(e.message));}}><IShare size={21}/></button>;

export function Viewer({list,...v}:Viewing & {list:Item[]}) {
  const {item}=v;
  switch(item.kind) {
    case "image": return <Frame v={v} tools={share(v)}><Pictures list={list} v={v}/></Frame>;
    case "pdf": return <Frame v={v} tools={share(v)}><Pdf key={item.path+item.modified} item={item} say={v.say}/></Frame>;
    case "video": case "audio": return <Media key={item.path} v={v}/>;
    case "archive": case "app": return <Frame v={v}><Nothing item={item} say={v.say}/></Frame>;
  }
  return <Doc key={item.path} v={v}/>;
}

/** A swipe goes to the next. */
function Pictures({list,v}:{list:Item[];v:Viewing}) {
  const {item}=v;
  const at=list.findIndex(i=>i.path===item.path);
  return <><Picture key={item.path+item.modified} src={pictureURL(item)} first={smallURL(item)} name={item.name}
    turn={by=>{const next=list[at+by];return next && (()=>v.open(next));}}
    failed={<Nothing item={item} say={v.say} why="This picture can’t be shown here. Another app on your phone may be able to open it."/>}/>
    {list.length>1 && <small className="count">{at+1} of {list.length}</small>}</>;
}

/** The pages are drawn by Android. Only the ones in sight are asked for. */
function Pdf({item,say}:{item:Item;say:(s:string)=>void}) {
  const [doc,setDoc]=useState<{key:string;pages:[number,number][]}>();
  const [problem,setProblem]=useState("");
  const box=useRef<HTMLDivElement>(null);
  const [view,setView]=useState({w:0,h:0,top:0});
  const [zoom,setZoom]=useState(1);
  const [sharp,setSharp]=useState(1);
  const keep=useRef<{left:number;top:number}|undefined>(undefined); // where to scroll once a zoom is laid out
  useEffect(()=>{
    let on=true, key="";
    call<{key:string;pages:[number,number][]}>("drivePdf",{item}).then(d=>{key=d.key;if(on)setDoc(d);else void call("driveClosePdf",{key});},e=>{if(on)setProblem(e.message);});
    return ()=>{on=false;if(key)void call("driveClosePdf",{key});else void call("driveStopFetch");};
  },[]);
  const gap=10;
  const {tops,widths,high}=useMemo(()=>{
    const wide=Math.max(1,...(doc?.pages ?? []).slice(0,2000).map(p=>p[0]));
    const tops:number[]=[], widths:number[]=[];let at=gap;
    for(const [w,h] of doc?.pages ?? []) {const px=(view.w-2*gap)*zoom*w/wide;tops.push(at);widths.push(px);at+=px*h/w+gap;}
    return {tops,widths,high:at};
  },[doc,view.w,zoom]);
  useLayoutEffect(()=>{
    const el=box.current;if(!el)return;
    const measure=()=>setView(s=>({...s,w:el.clientWidth,h:el.clientHeight}));
    measure();
    const o=new ResizeObserver(measure);o.observe(el);return ()=>o.disconnect();
  },[!!doc]);
  useLayoutEffect(()=>{
    const k=keep.current, el=box.current;
    if(k && el){el.scrollLeft=k.left;el.scrollTop=k.top;keep.current=undefined;}
  },[zoom]);
  useEffect(()=>{const t=setTimeout(()=>setSharp(zoom),250);return ()=>clearTimeout(t);},[zoom]);
  const now=useRef(zoom);now.current=zoom;
  const zoomTo=(next:number,x:number,y:number)=>{
    const el=box.current!, z=Math.max(1,Math.min(5,next)), by=z/now.current;
    if(by===1)return;
    keep.current={left:(el.scrollLeft+x)*by-x,top:(el.scrollTop+y)*by-y};
    now.current=z;setZoom(z);
  };
  useEffect(()=>{
    const el=box.current;if(!el)return;
    let far=0, tap={x:0,y:0,time:0}, moved=false;
    const spread=(t:TouchList)=>Math.hypot(t[0].clientX-t[1].clientX,t[0].clientY-t[1].clientY)||1;
    const down=(e:TouchEvent)=>{moved=e.touches.length>1;if(e.touches.length===2){far=spread(e.touches);if(e.cancelable)e.preventDefault();}};
    const move=(e:TouchEvent)=>{
      moved=true;
      if(e.touches.length!==2)return;
      if(e.cancelable)e.preventDefault();
      const b=el.getBoundingClientRect(), next=spread(e.touches);
      zoomTo(now.current*next/far,(e.touches[0].clientX+e.touches[1].clientX)/2-b.left,(e.touches[0].clientY+e.touches[1].clientY)/2-b.top);
      far=next;
    };
    const up=(e:TouchEvent)=>{
      if(e.touches.length || moved)return;
      const b=el.getBoundingClientRect(), t=e.changedTouches[0], x=t.clientX-b.left, y=t.clientY-b.top;
      if(e.timeStamp-tap.time<320 && Math.hypot(x-tap.x,y-tap.y)<40){zoomTo(now.current>1?1:2.2,x,y);tap.time=0;}
      else tap={x,y,time:e.timeStamp};
    };
    el.addEventListener("touchstart",down,{passive:false});el.addEventListener("touchmove",move,{passive:false});el.addEventListener("touchend",up);
    return ()=>{el.removeEventListener("touchstart",down);el.removeEventListener("touchmove",move);el.removeEventListener("touchend",up);};
  },[!!doc]);
  if(problem)return <Nothing item={item} why={problem} say={say}/>;
  if(!doc)return <Coming item={item}/>;
  const page=Math.max(0,tops.findLastIndex(t=>t<=view.top+view.h/3));
  const pixels=(w:number)=>Math.min(3200,Math.ceil(w*window.devicePixelRatio/200)*200);
  return <><div className="paper" ref={box} onScroll={e=>{const top=e.currentTarget.scrollTop;setView(s=>({...s,top}));}}>
    <div style={{height:high,width:view.w*zoom}}>{doc.pages.map((p,i)=>{
      const h=widths[i]*p[1]/p[0];
      if(tops[i]>view.top+view.h*2 || tops[i]+h<view.top-view.h)return null;
      const url=(w:number)=>`/drive/pdf?key=${doc.key}&n=${i}&w=${pixels(w)}`;
      return <figure key={i} style={{top:tops[i],left:gap*zoom,width:widths[i],height:h}}>
        <img src={url(widths[i]/zoom)} alt={"Page "+(i+1)}/>{sharp>1.2 && <img src={url(widths[i]/zoom*sharp)} alt=""/>}
      </figure>;
    })}</div>
  </div><small className="count">{page+1} of {doc.pages.length}</small></>;
}

function Media({v}:{v:Viewing}) {
  const {item}=v;
  const [failed,setFailed]=useState(false);
  const [full,setFull]=useState(false);
  const turn=(on:boolean)=>{setFull(on);void call("fullscreen",{on});};
  useEffect(()=>{v.back.current=()=>{if(!full)return false;turn(false);return true;};return ()=>{v.back.current=undefined;};},[full]);
  useEffect(()=>()=>{void call("fullscreen",{on:false});},[]);
  const body=failed ? <Nothing item={item} say={v.say} why={`Your phone can’t play this ${item.kind==="video"?"video":"sound"} here. Another app may be able to.`}/>
    : item.kind==="video" ? <div className="stage"><video controls autoPlay playsInline controlsList="nofullscreen nodownload noremoteplayback" disablePictureInPicture
      poster={smallURL(item)} src={fileURL(item)} onError={()=>setFailed(true)}/></div>
    : <div className="nothing"><KindIcon item={item} size={64}/><b>{item.name}</b><audio controls autoPlay controlsList="nodownload noremoteplayback" src={fileURL(item)} onError={()=>setFailed(true)}/></div>;
  if(full)return <div className="viewer">{body}</div>;
  return <Frame v={v} tools={<>{item.kind==="video" && !failed && <button aria-label="Full screen" onClick={()=>turn(true)}><IMax size={21}/></button>}{share(v)}</>}>{body}</Frame>;
}
