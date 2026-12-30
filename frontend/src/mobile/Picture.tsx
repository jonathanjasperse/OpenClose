// A picture to look at closely. Two fingers make it larger and move it, a
// double tap goes in and out, and it stays the way it is left.
import { useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { hold, zoomAt } from "./Screen";

export function Picture({src,first,name,turn,away,failed}:{
  src:string; name:string;
  /** A smaller one to show until the picture is here. */
  first?:string;
  /** What a swipe to the next or the last one opens, if there is one. */
  turn?:(by:1|-1)=>(()=>void)|undefined;
  /** A tap beside the picture. */
  away?:()=>void;
  /** Shown when the picture can't be. */
  failed:ReactNode;
}) {
  const box=useRef<HTMLDivElement>(null);
  const [view,setView]=useState({w:1,h:1});
  const [shape,setShape]=useState(0);
  const [spot,setSpot]=useState({x:0,y:0,scale:1});
  const [slide,setSlide]=useState(0);
  const [broken,setBroken]=useState(false);
  const [ready,setReady]=useState(false);
  const fingers=useRef(new Map<number,{x:number;y:number}>());
  const start=useRef({x:0,y:0,moved:false});
  const tapped=useRef({x:0,y:0,time:0});
  useLayoutEffect(()=>{
    const measure=()=>{const b=box.current!.getBoundingClientRect();setView({w:b.width,h:b.height});};
    measure();
    const o=new ResizeObserver(measure);
    o.observe(box.current!);return ()=>o.disconnect();
  },[]);
  const pic=!shape ? {w:view.w,h:view.h} : view.w/view.h>shape ? {w:view.h*shape,h:view.h} : {w:view.w,h:view.w/shape};
  const held=hold(spot,view,pic);
  const place=(e:React.PointerEvent)=>{const b=box.current!.getBoundingClientRect();return {x:e.clientX-b.left,y:e.clientY-b.top};};
  const middle=()=>{const p=[...fingers.current.values()];return {x:(p[0].x+p[1].x)/2,y:(p[0].y+p[1].y)/2,far:Math.hypot(p[0].x-p[1].x,p[0].y-p[1].y)||1};};
  function lift(e:React.PointerEvent) {
    if(!fingers.current.delete(e.pointerId) || fingers.current.size)return;
    const p=place(e), s=start.current;
    if(Math.abs(slide)>Math.min(90,view.w/5))turn?.(slide<0?1:-1)?.();
    setSlide(0);
    if(s.moved || e.type!=="pointerup")return;
    const last=tapped.current;
    if(e.timeStamp-last.time<320 && Math.hypot(p.x-last.x,p.y-last.y)<40) {
      tapped.current={x:0,y:0,time:0};
      setSpot(held.scale>1 ? {x:0,y:0,scale:1} : hold(zoomAt(held,2.6,p.x,p.y),view,pic));
    } else {
      tapped.current={...p,time:e.timeStamp};
      const inside=p.x>=held.x && p.x<=held.x+pic.w*held.scale && p.y>=held.y && p.y<=held.y+pic.h*held.scale;
      if(!inside)away?.();
    }
  }
  const look={width:pic.w,height:pic.h,transform:`translate(${held.x+slide}px,${held.y}px) scale(${held.scale})`};
  return <div className="stage" ref={box}
    onPointerDown={e=>{
      if((e.target as Element).closest("button"))return; // what to do about one that can't be shown
      e.currentTarget.setPointerCapture(e.pointerId);
      const p=place(e);fingers.current.set(e.pointerId,p);
      if(fingers.current.size===1)start.current={...p,moved:false};else {start.current.moved=true;setSlide(0);}
    }}
    onPointerMove={e=>{
      const old=fingers.current.get(e.pointerId);
      if(!old)return;
      const p=place(e);
      if(fingers.current.size===2) {
        const a=middle();fingers.current.set(e.pointerId,p);const b=middle();
        setSpot(s=>{const now=hold(s,view,pic);return hold(zoomAt({...now,x:now.x+b.x-a.x,y:now.y+b.y-a.y},b.far/a.far,b.x,b.y),view,pic);});
        return;
      }
      fingers.current.set(e.pointerId,p);
      const s=start.current;
      if(Math.hypot(p.x-s.x,p.y-s.y)>9)s.moved=true;
      if(!s.moved || fingers.current.size!==1)return;
      if(held.scale>1)setSpot(s=>{const now=hold(s,view,pic);return hold({...now,x:now.x+p.x-old.x,y:now.y+p.y-old.y},view,pic);});
      else if(turn){const by=p.x-s.x;setSlide(turn(by<0?1:-1)?by:by/4);}
    }}
    onPointerUp={lift} onPointerCancel={lift}>
    {broken ? failed : <>
      {first && !ready && <img src={first} alt="" style={look} draggable={false} onLoad={e=>{const i=e.currentTarget;if(!shape)setShape(i.naturalWidth/i.naturalHeight);}}/>}
      <img src={src} alt={name} draggable={false} style={{...look,opacity:ready?1:0}} onError={()=>setBroken(true)}
        onLoad={e=>{const i=e.currentTarget;if(i.naturalWidth)setShape(i.naturalWidth/i.naturalHeight);setReady(true);}}/>
    </>}
  </div>;
}
