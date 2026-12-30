import { createContext, useContext, useEffect } from "react";
import { ICheck, IPlay, IStop } from "../components/Icons";
import type { Message } from "../lib/types";
import { call } from "./bridge";
import { spokenReply } from "./spoken";

export const voices=["George","Fable","Daniel","Lewis"];
export const defaults={voice:0,speed:1,robot:true,auto:false,id:"",paused:false,ready:false};
export type ReaderState=typeof defaults;
export const Reader=createContext({state:defaults,disabled:false});
const preview="voice-preview";
let warmed=false;

function Speaker() {
  return <svg width="21" height="21" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
    <path d="M3 9h4l5-4v14l-5-4H3zM15.5 8.5a5 5 0 0 1 0 7M18.5 5.5a9 9 0 0 1 0 13"/>
  </svg>;
}

function Controls() {
  const {state}=useContext(Reader);
  return <>
    <button aria-label={state.paused?"Resume reading":"Pause reading"} onClick={()=>call("toggleReader")}>
      {state.paused?<IPlay size={22}/>:<svg width="20" height="20" viewBox="0 0 20 20" fill="currentColor"><rect x="4" y="3" width="4" height="14" rx="1"/><rect x="12" y="3" width="4" height="14" rx="1"/></svg>}
    </button>
    <button aria-label="Stop reading" onClick={()=>call("stopReader")}><IStop size={23}/></button>
  </>;
}

export const read=(message:Message)=>call("speak",{id:message.id,text:spokenReply(message)});

export function ReadReply({message}:{message:Message}) {
  const {state,disabled}=useContext(Reader);
  useEffect(()=>{
    if(!warmed){warmed=true;void call("warmReader");}
  },[]);
  return state.id===message.id ? <Controls/> :
    <button aria-label="Read aloud" disabled={disabled} onClick={()=>read(message)}><Speaker/></button>;
}

export function Player() {
  const {state}=useContext(Reader);
  if(!state.id)return null;
  return <div className="reader-bar">
    <Speaker/><span role="status">{state.paused?"Paused":state.ready?"Reading aloud":"Preparing audio…"}</span>
    <Controls/>
  </div>;
}

export function ReaderSettings({update}:{update:(state:ReaderState)=>void}) {
  const {state,disabled}=useContext(Reader);
  async function change(diff:Partial<ReaderState>){
    update(await call<ReaderState>("readerSettings",{...state,...diff}));
  }
  return <section className="reader-settings">
    <h3>Read aloud</h3>
    <p>British English · Generated on this phone</p>
    <label>Voice<select value={state.voice} onChange={e=>{
      const voice=Number(e.target.value);void change({voice,robot:voice===0});
    }}>{voices.map((name,i)=><option key={name} value={i}>{name}</option>)}</select></label>
    <label>Style<select value={state.robot?"robot":"natural"} onChange={e=>change({robot:e.target.value==="robot"})}>
      <option value="robot">Robot · Lower pitch</option><option value="natural">Natural</option>
    </select></label>
    <label>Speed<select value={state.speed.toFixed(2)} onChange={e=>change({speed:Number(e.target.value)})}>
      {[.8,.9,1,1.1,1.2,1.3,1.5].map(n=><option key={n} value={n.toFixed(2)}>{n}×</option>)}
    </select></label>
    <div className="reader-auto">
      <span>Read replies when they finish</span>
      <button className="pill" role="switch" aria-checked={state.auto} aria-label="Read replies when they finish" onClick={()=>change({auto:!state.auto})}>{state.auto?<><ICheck/>On</>:"Off"}</button>
    </div>
    <p>Reads the chat you have open, while OpenClose is on your screen.</p>
    <div className="preview-controls">
      <button className="pill bright" disabled={disabled} onClick={()=>call("speak",{id:preview,
        text:"Your project is ready. You can see the code in our conversation history."})}><Speaker/>Preview voice</button>
      {state.id && <Controls/>}
    </div>
    <p>{state.id?"Changes apply the next time you press play. ":""}Tap the speaker beside Copy to listen. Reading continues when the screen locks and stops when you dictate.</p>
  </section>;
}
