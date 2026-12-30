// How long a conversation the computer's model can keep in mind. The computer
// works out what a length means there; the phone only shows it and asks.
import { useEffect, useState } from "react";
import { call } from "./bridge";
import { MIN_CONTEXT, SLIDER_STEPS, fullLength, gigabytes, lengthAt, positionOf, shortLength } from "../lib/modelOptions";

interface Plan { max:number; auto:number; context:number; memory:number; ram:number; tight:boolean }

/** Give it the model's ID as its key, so another model starts afresh. */
export function ContextLength({id,saved,disabled,writing,done,say}:{
  id:string; saved:number; disabled:boolean; writing:boolean; done:()=>Promise<void>; say:(text:string)=>void;
}){
  const [length,setLength]=useState(saved); // 0 is Auto
  const [plan,setPlan]=useState<Plan>();
  const [busy,setBusy]=useState(false);
  useEffect(()=>setLength(saved),[saved]);
  useEffect(()=>{
    let current=true;
    // Not on every step of a drag.
    const timer=setTimeout(()=>{
      call<Plan>("plan",{id,context:length}).then(p=>{if(current)setPlan(p);},e=>{if(current)say((e as Error).message);});
    },plan?160:0);
    return ()=>{current=false;clearTimeout(timer);};
  },[id,length]);
  async function save(){
    setBusy(true);
    try {
      await call("context",{id,context:length});
      await done();
      say(writing?"Saved. Your computer loads the model again after the reply being written.":"Saved. Your computer is loading the model with this length.");
    } finally {setBusy(false);}
  }
  const shown=plan ? Math.min(length || plan.auto,plan.max) : 0;
  const text=plan ? (length ? fullLength(shown) : "Auto · "+fullLength(shown)) : "…";
  return <div className="context">
    <div className="line"><label htmlFor="context">Context length</label><b>{text}</b></div>
    <input id="context" type="range" min={0} max={SLIDER_STEPS} step={1} className={length?"":"auto"} disabled={!plan || disabled || busy}
      value={plan ? positionOf(shown,plan.max) : 0} aria-valuetext={text}
      onChange={e=>plan && setLength(lengthAt(Number(e.target.value),plan.max))}/>
    <div className="line ends" aria-hidden="true"><small>{shortLength(MIN_CONTEXT)}</small><small>{plan && shortLength(plan.max)}</small></div>
    <p>How much the AI can keep in mind at once, in tokens. A token is a word or a piece of one. {plan && (plan.tight ?
      <b>This needs about {gigabytes(plan.memory)}, more memory than your computer can spare. It may be very slow or fail to load.</b> :
      <>This takes about {gigabytes(plan.memory)} of your computer's {gigabytes(plan.ram)} of memory.</>)}</p>
    {(length!==0 || length!==saved) && <div className="line">
      <button className="pill" disabled={disabled || busy || !length} onClick={()=>setLength(0)}>Use Auto</button>
      <button className="pill bright" disabled={disabled || busy || !plan || length===saved} onClick={save}>{busy?"Saving…":"Save and load"}</button>
    </div>}
  </div>;
}
