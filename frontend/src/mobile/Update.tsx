// Newer versions of the phone app. Update.java looks for them, has Android
// download one, and hands it to Android to install.
import { useEffect, useRef, useState } from "react";
import { ICheck, IClose } from "../components/Icons";
import { putOff, showNotice } from "../lib/update";
import { call } from "./bridge";
import { room } from "./files";
import { Box } from "./parts";

export interface Update {
  on: boolean;       // the daily check
  current: string;   // the version of this app
  version: string;   // a newer one, or empty
  size: number;
  done: number;
  state: ""|"available"|"downloading"|"ready"|"failed";
  page: string;      // says what is new
  allowed: boolean;  // Android lets this app install its update
}

export function useUpdate(say:(text:string)=>void) {
  const [now,setNow]=useState<Update>();
  const [asking,setAsking]=useState(false); // for Android's permission
  const [busy,setBusy]=useState(false);
  const wanted=useRef(false); // the user tapped Update, so it goes on by itself
  const waits=useRef(false);waits.current=asking;

  async function run(op:string,data:object={}){
    const s=await call<Update>(op,data);
    if(s.state==="failed"){
      wanted.current=false;s.state="available";
      say("The download stopped. Check your connection and free storage, then tap Update again.");
    }
    setNow(s);
    return s;
  }
  async function install(s=now){
    if(!s?.allowed){setAsking(true);return;}
    setAsking(false);setBusy(true);
    try {await run("updateInstall");}
    catch(e){void run("updateState").catch(()=>{});throw e;}
    finally {setBusy(false);}
  }
  async function get(){wanted.current=true;await run("updateGet");}
  async function stop(){wanted.current=false;await run("updateStop");}

  useEffect(()=>{
    async function look(){
      if(document.hidden)return;
      try {
        const s=await run("updateState");
        if(waits.current && s.allowed)await install(s); // back from Android's settings
        await run("updateLook");
      } catch {/* No connection. It tries again the next time the app is opened. */}
    }
    void look();
    document.addEventListener("visibilitychange",look);
    return ()=>document.removeEventListener("visibilitychange",look);
  },[]);
  const loading=now?.state==="downloading";
  useEffect(()=>{
    if(!loading)return;
    const t=setInterval(()=>{
      if(document.hidden)return;
      void run("updateState").then(s=>{
        if(s.state!=="ready" || !wanted.current)return;
        wanted.current=false;
        return install(s);
      }).catch(e=>say(e.message));
    },1000);
    return ()=>clearInterval(t);
  },[loading]);
  return {now,busy,asking,setAsking,run,install,get,stop,later(){putOff(now!,localStorage,Date.now());setNow({...now!});}};
}
type Handle=ReturnType<typeof useUpdate>;

const title=(u:Update)=>u.state==="downloading"?"Downloading OpenClose "+u.version:"OpenClose "+u.version+(u.state==="ready"?" is ready to install":" is out");
const detail=(u:Update)=>u.state==="downloading"?(u.done?room(u.done)+" of "+room(u.size):"Starting…"):u.state==="ready"?"The app closes. Open it again after":room(u.size)+" to download";

function Next({update:{now,busy,install,get,stop}}:{update:Handle}) {
  return now!.state==="downloading" ? <button onClick={stop}>Cancel</button> :
    <button className="bright" disabled={busy} onClick={()=>now!.state==="ready"?install():get()}>{busy?"Opening…":now!.state==="ready"?"Install":"Update"}</button>;
}

/** Says above the message box that a newer version is out. */
export function UpdateNotice({update}:{update:Handle}) {
  const {now,later}=update;
  if(!now || !now.on && now.state!=="downloading" || !showNotice(now,localStorage,Date.now()))return null;
  return <div className="waiting goal update" role="status">
    <span><b>{title(now)}</b><small>{detail(now)}</small></span>
    <Next update={update}/>
    {now.state!=="downloading" && <button aria-label="Remind me later" onClick={later}><IClose size={16}/></button>}
  </div>;
}

/** What Android wants to know before it installs the first update. */
export function UpdateBox({update:{asking,setAsking}}:{update:Handle}) {
  if(!asking)return null;
  return <Box title="Allow the update" close={()=>setAsking(false)}>
    <p>Android wants your OK before OpenClose may install its own updates. On the next screen, switch on “Allow from this source”, then come back here.</p>
    <div className="answers"><button className="pill" onClick={()=>setAsking(false)}>Cancel</button>
      <button className="pill bright" onClick={()=>call("updateAllow")}>Continue</button></div>
  </Box>;
}

export function UpdateSettings({update}:{update:Handle}) {
  const {now,run}=update;
  const [said,setSaid]=useState("");
  if(!now)return null;
  async function check(){
    setSaid("Asking GitHub…");
    try {setSaid((await run("updateLook",{asked:true})).version?"":"There is no newer version to install.");}
    catch(e){setSaid((e as Error).message);}
  }
  return <section className="reader-settings">
    <h3>Updates</h3>
    <p>This is OpenClose {now.current}.</p>
    <div className="reader-auto"><span>Check for updates</span>
      <button className="pill" role="switch" aria-checked={now.on} aria-label="Check for updates" onClick={()=>run("updateSwitch",{on:!now.on})}>{now.on?<><ICheck/>On</>:"Off"}</button></div>
    <p>Once a day, the app asks OpenClose’s page on GitHub whether a newer version is out. Nothing about you is sent, and an update is only installed when you tap the button for it.</p>
    {now.version ? <>
      <div className="waiting goal update"><span><b>{title(now)}</b><small>{detail(now)}</small></span><Next update={update}/></div>
      <button className="row" onClick={()=>call("open",{url:now.page})}>What’s new in {now.version} ›</button>
    </> : <>
      <button className="row" disabled={said.endsWith("…")} onClick={check}>Check now</button>
      {said && <p role="status">{said}</p>}
    </>}
  </section>;
}
