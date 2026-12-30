// The AI's skills, which live on the computer. The same list as its Skills
// page, to read, change and switch from the phone.
import { useEffect, useState } from "react";
import { ICheck } from "../components/Icons";
import type { Skill } from "../lib/types";
import { call } from "./bridge";

type Edit = { id:string; name:string; when:string; text:string; for:string };
const fresh:Edit={id:"",name:"",when:"",text:"",for:""};

/** `changed` is anything that changes when the computer has news. */
export function Skills({changed,online,say}:{changed:unknown; online:boolean; say:(text:string)=>void}){
  const [list,setList]=useState<Skill[]>();
  const [edit,setEdit]=useState<Edit>();
  const [busy,setBusy]=useState(false);
  const [sure,setSure]=useState(false); // asked once before deleting
  useEffect(()=>{
    let current=true;
    if(online)call<Skill[]|null>("skills").then(l=>{if(current)setList(l ?? []);},e=>{if(current)say((e as Error).message);});
    return ()=>{current=false;};
  },[changed,online]);
  useEffect(()=>setSure(false),[edit?.id]);

  async function change(what:object,then?:()=>void){
    setBusy(true);
    try {setList(await call<Skill[]|null>("skill",what) ?? []);then?.();}
    catch(e){say((e as Error).message);}
    finally {setBusy(false);}
  }
  const off=busy || !online;

  if(edit)return <div className="list skill-edit">
    <label>Name<input value={edit.name} maxLength={60} placeholder="Weekly report" onChange={e=>setEdit({...edit,name:e.target.value})}/></label>
    <label>When to use it<input value={edit.when} maxLength={240} placeholder="The user asks for the weekly report." onChange={e=>setEdit({...edit,when:e.target.value})}/></label>
    <label>What the AI should do<textarea rows={8} value={edit.text} maxLength={8000} placeholder="One instruction per line" onChange={e=>setEdit({...edit,text:e.target.value})}/></label>
    <label>Where<select value={edit.for} onChange={e=>setEdit({...edit,for:e.target.value})}>
      <option value="">Chats and coding</option><option value="chat">Chats only</option><option value="coding">Coding only</option>
    </select></label>
    <div className="line">
      <button className="pill" disabled={busy} onClick={()=>setEdit(undefined)}>Cancel</button>
      <button className="pill bright" disabled={off || !edit.name.trim() || !edit.text.trim()} onClick={()=>change({do:"save",...edit},()=>setEdit(undefined))}>{busy?"Saving…":"Save"}</button>
    </div>
    {edit.id && <button className="row danger" disabled={off} onClick={()=>sure?change({do:"delete",id:edit.id},()=>setEdit(undefined)):setSure(true)}>
      {sure?"Tap again to delete it":"Delete this skill"}</button>}
  </div>;

  const asked=(list ?? []).filter(s=>s.new || s.draft), mine=(list ?? []).filter(s=>!s.new);
  return <div className="list">
    <p>Instructions for the tasks you repeat. The AI uses the right one by itself, here and on your computer.</p>
    {asked.map(s=>{const t=s.draft ?? s;return <section className="approval" key={s.id}>
      <strong>{s.new?"The AI suggests: ":"The AI suggests a change to "}{t.name}</strong>
      <p>{t.when}</p><pre><code>{t.text}</code></pre>
      <div className="line">
        <button className="pill" disabled={off} onClick={()=>change({do:"decline",id:s.id})}>Don't use it</button>
        <button className="pill bright" disabled={off} onClick={()=>change({do:"accept",id:s.id})}>Use it</button>
      </div>
    </section>;})}
    {mine.map(s=><div className="skill" key={s.id}>
      <button className="row" onClick={()=>setEdit({id:s.id,name:s.name,when:s.when,text:s.text,for:s.for ?? ""})}><span>{s.name}<small>{s.when}</small></span></button>
      <button className="pill" role="switch" aria-checked={!s.off} aria-label={s.name} disabled={off} onClick={()=>change({do:s.off?"on":"off",id:s.id})}>{s.off?"Off":<><ICheck/>On</>}</button>
    </div>)}
    {list && !list.length && <p className="muted">No skills yet. Write one here, or tell the AI in a chat: “Make a skill for my weekly report.”</p>}
    <button className="pill bright" disabled={off || !list} onClick={()=>setEdit(fresh)}>New skill</button>
  </div>;
}
