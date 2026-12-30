// The people the agent knows, kept on the computer. The same list as its
// Contacts page, to read and change from the phone.
import { useEffect, useState } from "react";
import type { Contact } from "../lib/types";
import { call } from "./bridge";

type Edit = { id:string; name:string; emails:string; bio:string };
const fresh:Edit={id:"",name:"",emails:"",bio:""};

/** `changed` is anything that changes when the computer has news. */
export function Contacts({changed,online,say}:{changed:unknown; online:boolean; say:(text:string)=>void}){
  const [list,setList]=useState<Contact[]>();
  const [edit,setEdit]=useState<Edit>();
  const [filter,setFilter]=useState("");
  const [busy,setBusy]=useState(false);
  const [sure,setSure]=useState(false); // asked once before deleting
  useEffect(()=>{
    let current=true;
    if(online)call<Contact[]|null>("contacts").then(l=>{if(current)setList(l ?? []);},e=>{if(current)say((e as Error).message);});
    return ()=>{current=false;};
  },[changed,online]);
  useEffect(()=>setSure(false),[edit?.id]);

  async function change(what:object){
    setBusy(true);
    try {setList(await call<Contact[]|null>("contact",what) ?? []);setEdit(undefined);}
    catch(e){say((e as Error).message);}
    finally {setBusy(false);}
  }
  const off=busy || !online;

  if(edit)return <div className="list skill-edit">
    <label>Name<input value={edit.name} maxLength={80} placeholder="Stefan Berg" onChange={e=>setEdit({...edit,name:e.target.value})}/></label>
    <label>Email<input value={edit.emails} inputMode="email" autoCapitalize="none" spellCheck={false} placeholder="stefan@example.com" onChange={e=>setEdit({...edit,emails:e.target.value})}/></label>
    <p>For more than one, put a comma between them. The first is the one used.</p>
    <label>Who they are<textarea rows={4} value={edit.bio} maxLength={600} placeholder="My accountant. Wants invoices as PDF." onChange={e=>setEdit({...edit,bio:e.target.value})}/></label>
    <div className="line">
      <button className="pill" disabled={busy} onClick={()=>setEdit(undefined)}>Cancel</button>
      <button className="pill bright" disabled={off || !edit.name.trim()} onClick={()=>change({do:"save",contact:{id:edit.id,name:edit.name,bio:edit.bio,
        emails:edit.emails.split(/[,;\s]+/).filter(Boolean)}})}>{busy?"Saving…":"Save"}</button>
    </div>
    {edit.id && <button className="row danger" disabled={off} onClick={()=>sure?change({do:"delete",contact:{id:edit.id}}):setSure(true)}>
      {sure?"Tap again to delete them":"Delete this contact"}</button>}
  </div>;

  const words=filter.toLowerCase().split(/\s+/).filter(Boolean);
  const shown=(list ?? []).filter(c=>{const all=[c.name,c.bio,...(c.emails ?? [])].join(" ").toLowerCase();return words.every(w=>all.includes(w));});
  return <div className="list">
    <p>The people your agent knows. Say “email it to Stefan” and it finds the address here.</p>
    {(list?.length ?? 0)>7 && <input type="search" value={filter} onChange={e=>setFilter(e.target.value)} placeholder="Find someone"/>}
    {shown.map(c=><div className="skill" key={c.id}>
      <button className="row" onClick={()=>setEdit({id:c.id,name:c.name,emails:(c.emails ?? []).join(", "),bio:c.bio})}>
        <span>{c.name}<small>{c.bio}</small><small>{c.emails?.join(", ") || "No email address"}</small></span></button>
    </div>)}
    {list && !list.length && <p className="muted">No contacts yet. Add someone here, or tell the agent: “Maya is my plumber, her email is maya@example.com.”</p>}
    {!!list?.length && !shown.length && <p className="muted">Nobody matches that.</p>}
    <button className="pill bright" disabled={off || !list} onClick={()=>setEdit(fresh)}>New contact</button>
  </div>;
}
