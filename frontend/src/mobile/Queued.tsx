// Changes a message that is still waiting for its turn. The computer holds it
// for a minute at a time while the text is open here.
import { useEffect, useRef, useState } from "react";
import { call } from "./bridge";
import { Box } from "./parts";

export interface Queued { chat:string; id:string; text:string; files:number }

export function EditQueued({message:m,busy,cancel,save}:{message:Queued;busy:boolean;cancel:()=>void;save:(text:string)=>void}) {
  const [text,setText]=useState(m.text);
  const field=useRef<HTMLTextAreaElement>(null);
  useEffect(()=>{
    const el=field.current!;
    el.focus();el.setSelectionRange(m.text.length,m.text.length);el.scrollTop=el.scrollHeight;
    const t=setInterval(()=>{
      // If it was sent meanwhile, saving says so.
      if(!document.hidden)void call("queue",{id:m.chat,edit:m.id}).catch(()=>{});
    },20000);
    return ()=>clearInterval(t);
  },[]);
  // A touch beside the box doesn't throw away what was typed.
  return <Box title="Edit message" close={()=>{if(text===m.text)cancel();}}>
    <textarea ref={field} rows={6} aria-label="Message" value={text} disabled={busy} onChange={e=>setText(e.target.value)}/>
    <p>It isn’t sent while you edit it.{m.files>0 && (m.files===1?" Its file stays attached.":" Its files stay attached.")}</p>
    <div className="answers"><button className="pill" disabled={busy} onClick={cancel}>Cancel</button>
      <button className="pill bright" disabled={busy || (!text.trim() && !m.files)} onClick={()=>save(text)}>Save</button></div>
  </Box>;
}
