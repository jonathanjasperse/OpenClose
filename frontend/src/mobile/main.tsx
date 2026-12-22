import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { createRoot } from "react-dom/client";
import { IArrowUp, IBrain, IChip, IChevron, IShield, ICheck, IClose, ICode, IDownload, IFolder, IGlobe, IMicrophone, INew, IPaperclip, ISettings, ISidebar, IStop } from "../components/Icons";
import type { Chat, LibFile, Permission } from "../lib/types";
import { apply, call, subscribe, type Feed, type State, type Update } from "./bridge";
import { Row, imageURL, type Picture } from "./Thread";
import { Projects } from "./Projects";
import { Keyboard, Screen } from "./Screen";
import { chatDefaults, codingDefaults } from "../lib/mode";
import { closeEnlarged } from "../lib/enlarge";
import { Reader, ReaderSettings, Player, defaults } from "./Reader";
import "./mobile.css";

declare global { interface Window { goBack?:()=>boolean } }
type Panel = "pair" | "options" | "projects" | "chats" | "queue";
type Draft = {text:string; files:LibFile[]; folders:string[]};
const empty: Draft={text:"",files:[],folders:[]};
function ChatIcon() {
  return <svg width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinejoin="round"><path d="M21 11.5a9 9 0 0 1-13 8L3 21l1.5-5A9 9 0 1 1 21 11.5Z"/></svg>;
}
function ScreenIcon() {
  return <svg width="23" height="23" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round"><rect x="2.5" y="4" width="19" height="13" rx="2"/><path d="M8.5 20.5h7M12 17v3.5"/></svg>;
}
function App() {
  const [reader,setReader]=useState(defaults);
  const [address,setAddress]=useState("");
  const [ip,setIp]=useState("");
  const [code,setCode]=useState("");
  const [online,setOnline]=useState(false);
  const [problem,setProblem]=useState("");
  const [data,setData]=useState<State>();
  const [feed,setFeed]=useState<Feed>({});
  const [panel,setPanel]=useState<Panel>();
  const [filter,setFilter]=useState("");
  const [models,setModels]=useState<Record<string,string>>({});
  const [showThinking,setShowThinking]=useState(true);
  const [web,setWeb]=useState(false);
  const [efforts,setEfforts]=useState<Record<string,string>>({});
  const [permissions,setPermissions]=useState<Record<string,Permission>>({});
  const [coding,setCoding]=useState(false);
  // The computer's screen takes the place of the chat.
  const [screen,setScreen]=useState(false);
  const [full,fullScreen]=useState(false);
  const [control,setControl]=useState(false); // of its mouse and keyboard
  const setFull=(on:boolean)=>{fullScreen(on);void call("fullscreen",{on});};
  const [chats,setChats]=useState<(Chat|undefined)[]>([]);
  const [drafts,setDrafts]=useState<Record<string,Draft>>({});
  const [keyboard,setKeyboard]=useState(false);
  const [photo,zoom]=useState<Picture>();
  const [busy,setBusy]=useState("");
  const [voice,setVoice]=useState<""|"record"|"decode">("");
  const [hint,report]=useState("");
  const [below,setBelow]=useState(false);
  const scroll=useRef<HTMLDivElement>(null);
  const field=useRef<HTMLTextAreaElement>(null);
  const sticky=useRef(true);
  const holding=useRef<number|null>(null);
  const initial=useRef(true);
  const selection=useRef(["",""]);
  const revisions=useRef([0,0]);
  const mode=coding?1:0;
  const chat=chats[mode];
  const id=chat?.id || "";
  const key=id || (coding?"new-code":"new-chat");
  const draft=drafts[key] ?? {...empty,folders:chat?.folders ?? []};
  const live=feed[id];
  const queue=data?.queues?.[id];
  const queueing=!!(live || queue);
  const stateVersion=useRef(0);
  const locked=!!voice || !!busy;
  const projects=data?.projects ?? [];
  const names=projects.filter(p=>draft.folders.includes(p.id)).map(p=>p.name).join(", ");
  const modeKey=coding?"new-code":"new-chat";
  const lastModel=chat?.messages?.at(-1)?.modelId || chat?.messages?.at(-2)?.modelId;
  const selectedModel=[models[key],lastModel,models[modeKey],data?.model,data?.engine.modelId]
    .map(choice=>data?.models.find(m=>m.id===choice)).find(Boolean) ?? data?.models[0];
  const defaultEffort=(coding ? codingDefaults : chatDefaults).effort;
  const effort=efforts[key] ?? defaultEffort;
  const permission=permissions[key] ?? codingDefaults.permission;
  const setModel=(value:string)=>setModels(prev=>({...prev,[key]:value}));
  const setEffort=(value:string)=>setEfforts(prev=>({...prev,[key]:value}));
  const setPermission=(value:Permission)=>setPermissions(prev=>({...prev,[key]:value}));

  function patch(partial:Partial<Draft>){
    setDrafts(d=>({...d,[key]:{...(d[key]??draft),...partial}}));
  }
  async function refresh(){
    const version=++stateVersion.current;
    const s=await call<State>("state");
    if(version!==stateVersion.current)return;
    setData(s);
    if (initial.current) {
      initial.current=false;setWeb(s.web);setShowThinking(s.thinking);
    }
  }
  function put(index:number,c?:Chat){
    setChats(cs=>{const n=cs.slice();n[index]=c;return n;});
  }
  async function reload(index:number,chatID:string) {
    if (!chatID) return;
    const serial=++revisions.current[index];
    const c=await call<Chat>("chat",{id:chatID});
    if (serial===revisions.current[index] && selection.current[index]===chatID) put(index,c);
  }
  function choose(chatID=""){
    if(locked)return;
    setScreen(false);
    selection.current[mode]=chatID;
    put(mode);setPanel(undefined);sticky.current=true;setFilter("");
    if(chatID) {
      setBusy("Opening chat…");
      void reload(mode,chatID).finally(()=>setBusy(""));
    } else {
      setEfforts(prev=>({...prev,[modeKey]:defaultEffort}));
      setDrafts(d=>({...d,[modeKey]:{...empty,folders:coding?draft.folders:[]}}));
    }
  }

  useEffect(()=>{
    const fail=(e:PromiseRejectionEvent)=>{e.preventDefault();report(e.reason?.message || "Try again.");};
    window.addEventListener("unhandledrejection",fail);
    void call<string>("address").then(setAddress);
    void call<typeof defaults>("readerState").then(setReader);
    const running=new Map<string,string>();
    const off=subscribe(({type,data:payload})=>{
      if(type==="reader")setReader(payload);
      if(type==="failure") report(payload);
      if(type==="offline"){setOnline(false);setProblem(payload);}
      if(type!=="event")return;
      const e=payload as Update;
      if(e.type==="ping")return;
      if(e.type==="refresh"){void refresh();return;}
      setFeed(f=>apply(f,e));
      let started=false;
      if(e.type==="sync"){
        running.clear();
        Object.entries(e.active).forEach(([k,v])=>running.set(k,v.id));
        setOnline(true);setProblem("");
      } else if(e.type==="done") {
        if(running.get(e.chatId)===e.messageId) running.delete(e.chatId);
      } else if(e.type!=="error" && e.type!=="title" && running.get(e.chatId)!==e.messageId) {
        // A message may have been sent on the computer.
        running.set(e.chatId,e.messageId);
        started=true;
      }
      if(started || e.type==="done" || e.type==="title" || e.type==="sync"){
        void refresh();
        selection.current.forEach((k,i)=>{if(k && (e.type==="sync" || e.chatId===k)) void reload(i,k);});
      }
    });
    return ()=>{off();window.removeEventListener("unhandledrejection",fail);};
  },[]);
  useEffect(()=>{
    if(!hint)return;
    const t=setTimeout(()=>report(""),5500);return ()=>clearTimeout(t);
  },[hint]);
  useEffect(()=>{
    window.goBack=()=>{
      if(closeEnlarged())return true;
      if(photo)zoom(undefined);
      else if(panel)setPanel(undefined);
      else if(voice)cancel();
      else if(full)setFull(false);
      else if(screen)setScreen(false);
      else if(keyboard)setKeyboard(false);
      else return false;
      return true;
    };
    return ()=>{delete window.goBack;};
  });
  useEffect(()=>{if(keyboard) field.current?.focus();},[keyboard]);
  useEffect(()=>{if(panel==="chats" || panel==="projects" || panel==="options")void refresh();},[panel]);
  useLayoutEffect(()=>{
    const el=scroll.current;
    if(!el)return;
    function follow(){ if(sticky.current && el) el.scrollTop=el.scrollHeight; }
    setBelow(false);
    follow();
    const observer=new ResizeObserver(follow);
    observer.observe(el);observer.observe(el.firstElementChild!);
    return ()=>observer.disconnect();
  },[id,coding,online,screen]);
  useLayoutEffect(()=>{
    if(field.current){field.current.style.height="auto";field.current.style.height=field.current.scrollHeight+"px";}
  },[draft.text,keyboard]);

  async function pair(){
    setBusy("Pairing…");
    try {
      const host=await call<string>("pair",{address:ip,code});
      setAddress(host);setCode("");setPanel(undefined);
    } finally {setBusy("");}
  }
  async function forget(){
    await call("forget");stateVersion.current++;initial.current=true;
    setAddress("");setOnline(false);setProblem("");setData(undefined);
    setFeed({});setChats([]);selection.current=["",""];setDrafts({});setIp("");setCode("");
    setPermissions({});setEfforts({});setModels({});setWeb(false);
  }
  async function attach(){
    if(!online){setPanel("pair");return;}
    setBusy("Attaching file…");
    try {
      const file=await call<LibFile|false>("attach");
      if(file)patch({files:[...draft.files,file]});
    } finally {setBusy("");}
  }
  async function changeQueue(remove?:string){
    setBusy("Updating queue…");
    try {
      await call("queue",{id,remove,resume:!remove});
    } finally {
      setBusy("");
      void refresh();
    }
  }
  async function send(text=draft.text,redo=false){
    if(!redo && !text.trim() && !draft.files.length)return;
    if(!online){report("Reconnect to send your draft.");return;}
    if(!selectedModel){report("Choose an installed model on the computer first.");return;}
    if(coding && !draft.folders.length){setPanel("projects");return;}
    if(queueing && data && !data.queues){
      report("Update OpenClose on your computer to queue messages.");
      setKeyboard(true);return;
    }
    setBusy(queueing?"Queuing…":"Sending…");sticky.current=true;
    try {
      const result=await call<{id:string;queued?:string}>("send",{
        chatId:id,text,attachmentIds:draft.files.map(f=>f.id),webSearch:!coding && web,
        modelId:selectedModel?.id ?? "",regenerate:redo,coding,permission,effort,folders:coding?draft.folders:[],
      });
      selection.current[mode]=result.id;
      if(!id) {
        setModels(prev=>({...prev,[result.id]:selectedModel?.id ?? ""}));
        setEfforts(prev=>({...prev,[modeKey]:defaultEffort,[result.id]:effort}));
        setPermissions(prev=>({...prev,[result.id]:permission}));
      }
      if(!redo)setDrafts(d=>({...d,[key]:{...empty,folders:draft.folders},[result.id]:{...empty,folders:draft.folders}}));
      void refresh();
      if(result.queued)report("Queued on your computer");
      else await reload(mode,result.id).catch(()=>report("Sent. Reopen the chat to refresh it."));
    } catch(e) {
      if(!redo){patch({text});setKeyboard(true);}
      report((e as Error).message);
    } finally {setBusy("");}
  }
  function cancel(){
    holding.current=null;
    void call("cancel");
  }
  async function start(e:React.PointerEvent<HTMLButtonElement>){
    if(locked || !e.isPrimary || e.button!==0 || holding.current!==null)return;
    if(online && !selectedModel){report("Choose an installed model on the computer first.");return;}
    if(coding && online && !draft.folders.length){setPanel("projects");return;}
    e.preventDefault();e.currentTarget.setPointerCapture(e.pointerId);
    holding.current=e.pointerId;setVoice("record");report("");
    try {
      const words=await call<string>("start");
      if(!words)return;
      const text=[draft.text.trim(),words].filter(Boolean).join(" ");
      patch({text});
      if(online) await send(text);
      else {setKeyboard(true);report("Dictated locally. Pair your computer to send.");}
    } finally {holding.current=null;setVoice("");}
  }
  function release(e:React.PointerEvent<HTMLButtonElement>){
    if(holding.current!==e.pointerId)return;
    holding.current=null;
    const box=e.currentTarget.getBoundingClientRect();
    if(e.clientY<box.top-25 || e.clientX<box.left-10 || e.clientX>box.right+10){cancel();return;}
    setVoice("decode");
    void call("release");
  }

  const groups=data?.groups ?? [];
  const visible=(data?.chats ?? []).filter(c=>!!c.coding===coding && (c.title+" "+c.preview).toLowerCase().includes(filter.toLowerCase()));
  const subtitle=online ? (coding ? names || "Select a project" : !data ? "Loading models…" : selectedModel ? "Connected to desktop" : "Choose a model on your PC") : address ? "Reconnecting…" : "Pair your computer";
  const showSettings=()=>setPanel(online?"options":"pair");
  const switchMode=(next:boolean)=>{sticky.current=true;setCoding(next);setScreen(false);setFilter("");};
  const openList=()=>{setFilter("");setPanel(!online?"pair":coding?"projects":"chats");};
  const msgs=chat?.messages ?? [];

  const modelOptions=data?.models.map(m=><option key={m.id} value={m.id}>{m.name}</option>);
  const effortOptions=<>
    <option value="auto">Automatic</option><option value="off">Off</option><option value="low">Low</option>
    <option value="medium">Medium</option><option value="high">High</option>
  </>;
  const permissionOptions=<>
    <option value="ask">Ask before changes</option><option value="read">Read only</option>
    <option value="yolo">Full auto · Allow edits and runs</option>
  </>;

  const audio=useMemo(()=>({state:reader,disabled:!!voice}),[reader,voice]);
  return <Reader.Provider value={audio}><main className={screen?(full?"desktop full":"desktop"):""}>
    {!full && <header>
      <button aria-label="Open sidebar" onClick={openList} disabled={locked}><ISidebar size={23}/></button>
      <button className="heading" onClick={showSettings} disabled={locked}>
        <b>{screen?"Computer screen":chat?.title || (coding?"Coding":"OpenClose")}</b>
        <small><i className={online?"connected":""}/>{screen && online?(control?"You can click and type":"View only"):subtitle}</small>
      </button>
      <button aria-label="New chat" onClick={()=>choose()} disabled={locked}><INew size={22}/></button>
    </header>}
    {screen ? <Screen online={online} full={full} setFull={setFull} control={control} setControl={setControl} say={report}/> : <div className="thread" ref={scroll} onScroll={e=>{
      const s=e.currentTarget;sticky.current=s.scrollHeight-s.clientHeight-s.scrollTop<65;setBelow(!sticky.current);
    }}>
      <div className="messages" key={online?"online":"offline"}>
        {!msgs.length && !live && <div className="empty">
          <h1>{!address?"Connect OpenClose":coding?(names || "Choose a project"):"What’s on your mind?"}</h1>
          {!online ? <>
            <p>{problem || (address?"Connecting to "+address:"Pair with your desktop over Tailscale to start a chat.")}</p>
            <button className="pill" onClick={()=>setPanel("pair")} disabled={locked}>{address?"Connection settings":"Pair computer"}</button>
          </> : coding && !names ? <button className="pill" onClick={openList} disabled={locked}><IFolder/>Projects</button> :
            <p>{coding?"Ask about the code or describe a change.":"Hold to talk or switch to the keyboard."}</p>}
        </div>}
        {msgs.map((m,i)=><Row key={m.id} m={m} coding={coding} thinking={showThinking} zoom={zoom}
          redo={!coding && !queueing && i===msgs.length-1 && !locked ? ()=>send("",true):undefined}/>)}
        {live && !msgs.some(m=>m.id===live.id) && <Row key={live.id} m={live} live coding={coding} thinking={showThinking} zoom={zoom}/>}
      </div>
    </div>}
    {below && !screen && <button className="down" aria-label="Latest message" onClick={()=>{sticky.current=true;scroll.current?.scrollTo(0,scroll.current.scrollHeight);}}>↓</button>}
    {!full && <footer>
      <Player/>
      {address && !online && <button className="lost" onClick={()=>setPanel("pair")}>Disconnected · Check Tailscale</button>}
      {!screen && <>{online && queueing && <div className="waiting">
        {queue ? <button disabled={locked} onClick={()=>setPanel("queue")}>
          {queue.paused?"Queue paused · ":""}{queue.items.length} queued <IChevron size={15}/>
        </button> : <span>Next message will queue</span>}
        {live && <button className="stop" disabled={locked} onClick={()=>call("stop",{id})}><IStop size={16}/>Stop reply</button>}
      </div>}
      {online && <div className="quick">
        <label><IChip size={15}/><span>{selectedModel?.name || (data?"No models":"Loading…")}</span><IChevron size={12}/>
          <select aria-label="Desktop model" disabled={locked || !selectedModel} value={selectedModel?.id || ""} onChange={e=>setModel(e.target.value)}>{modelOptions}</select>
        </label>
        <label className={effort && effort!=="off"?"thinking-on":""}><IBrain size={16}/>
          <span>{coding?"":"Thinking · "}{effort ? effort[0].toUpperCase()+effort.slice(1) : "Auto"}</span><IChevron size={12}/>
          <select aria-label="Thinking" disabled={locked} value={effort} onChange={e=>setEffort(e.target.value)}>{effortOptions}</select>
        </label>
        {coding && <label><IShield size={15}/><span>{permission==="ask"?"Ask":permission==="read"?"Read only":"Full auto"}</span><IChevron size={12}/>
          <select aria-label="Coding permissions" disabled={locked} value={permission} onChange={e=>setPermission(e.target.value as Permission)}>{permissionOptions}</select>
        </label>}
      </div>}
      {draft.files.length>0 && <div className="chips">{draft.files.map(f=><button className="chip" key={f.id} disabled={locked}
        onClick={()=>patch({files:draft.files.filter(a=>a.id!==f.id)})}>{f.name}<IClose/></button>)}</div>}
      {keyboard ? <div className="compose">
        <button aria-label="Attach file" disabled={locked} onClick={attach}><IPaperclip size={21}/></button>
        <textarea rows={1} placeholder={queueing?"Queue a message":coding?"Ask about your project":"Message OpenClose"} ref={field} value={draft.text}
          disabled={locked} onChange={e=>patch({text:e.target.value})}/>
        <button aria-label="Voice mode" disabled={locked} onClick={()=>setKeyboard(false)}><IMicrophone size={22}/></button>
        <button className="send" aria-label={queueing?"Queue message":"Send"} disabled={locked || (!draft.text.trim() && !draft.files.length)}
          onClick={()=>send()}><IArrowUp size={21}/></button>
      </div> : <div className={"voice "+voice}>
        <button className="corner left" disabled={locked} aria-label="Keyboard mode" onClick={()=>setKeyboard(true)}><Keyboard/></button>
        <button className="corner right" disabled={locked} aria-label="Attach file" onClick={attach}><IPaperclip size={22}/></button>
        <button className="hold" aria-label={queueing?"Hold to queue":"Hold to talk"} disabled={!!busy && !voice}
          onPointerDown={start} onPointerUp={release} onPointerCancel={cancel}
          onLostPointerCapture={e=>{if(holding.current===e.pointerId)cancel();}} onContextMenu={e=>e.preventDefault()}>
          <IMicrophone size={55}/><span>{voice==="record"?(queueing?"Release to queue":"Release to send")+" · Slide up to cancel":voice==="decode"?"Transcribing on your phone…":busy || (queueing?"Hold to queue":draft.text?"Hold to add and send":"Hold to talk")}</span>
        </button>
      </div>}</>}
      <nav>
        <button aria-label="Settings" disabled={locked} onClick={()=>setPanel("pair")}><ISettings size={23}/></button>
        <div className="modes">
          <button aria-label="Chat" disabled={locked} aria-pressed={!coding && !screen} onClick={()=>switchMode(false)}><ChatIcon/>Chat</button>
          <button aria-label="Code" disabled={locked} aria-pressed={coding && !screen} onClick={()=>switchMode(true)}><ICode size={24}/>Code</button>
          <button aria-label="Screen" disabled={locked} aria-pressed={screen} onClick={()=>{setKeyboard(false);setScreen(true);}}><ScreenIcon/>Screen</button>
        </div>
        {screen ? <span className="gap"/> : coding ? <button aria-label="Projects" disabled={locked} onClick={openList}><IFolder size={23}/></button> :
          <button aria-label="Web search" disabled={locked} aria-pressed={web} onClick={()=>{setWeb(!web);report(web?"Web search off":"Web search and pictures on");}}><IGlobe size={22}/></button>}
      </nav>
    </footer>}

    {panel && <div className="shade" onClick={()=>setPanel(undefined)}>
      <aside onClick={e=>e.stopPropagation()}>
        <div className="line"><h2>{panel==="queue"?"Message queue":panel==="pair"?"Settings":panel==="options"?"Conversation":coding?"Code":"Chats"}</h2>
          <button aria-label="Close" onClick={()=>setPanel(undefined)}><IClose size={23}/></button></div>
        {panel==="queue" && <div className="list">
          {!queue ? <p>No messages waiting in this chat.</p> : <>
            <p>{queue.paused || "Your computer sends these in order after each reply, even when your phone is locked."}</p>
            {queue.paused && <button className="pill bright" disabled={locked || !online} onClick={()=>changeQueue()}>Resume queue</button>}
            {queue.items.map((m,i)=><div className="pending" key={m.id}>
              <div><small>#{i+1}{m.files>0 && " · "+m.files+(m.files===1?" file":" files")}</small>
                <div>{m.preview || "Attachment"}</div></div>
              <button aria-label={"Remove message "+(i+1)} disabled={locked || !online} onClick={()=>changeQueue(m.id)}><IClose size={20}/></button>
            </div>)}
          </>}
        </div>}
        {coding && (panel==="chats" || panel==="projects") && <div className="modes tabs">
          <button aria-pressed={panel==="projects"} onClick={()=>setPanel("projects")}>Projects</button>
          <button aria-pressed={panel==="chats"} onClick={()=>setPanel("chats")}>Chats</button>
        </div>}
        {panel==="projects" && <Projects items={projects} selected={draft.folders} change={folders=>patch({folders})} refresh={refresh} report={report}/>}
        {panel==="chats" && <div className="list">
          <button className="row" onClick={()=>choose()}><INew/>New {coding?"coding ":""}chat</button>
          <input type="search" value={filter} onChange={e=>setFilter(e.target.value)} placeholder="Find a chat"/>
          {[{id:"",name:"Recent"}, ...groups.filter(g=>!!g.coding===coding)].map(g=>{
            const list=visible.filter(c=>(c.folder||"")===g.id);
            if(!list.length)return null;
            return <section key={g.id}><small>{g.name}</small>
              {list.map(c=><button className="row" aria-pressed={id===c.id} key={c.id} onClick={()=>choose(c.id)}>
                {feed[c.id] && <i className="writing"/>}<span>{c.title || "Untitled"}<small>{data?.queues?.[c.id] && (data.queues[c.id].paused?"Queue paused · ":data.queues[c.id].items.length+" queued · ")}{c.preview}</small></span>
              </button>)}</section>;
          })}
          {!visible.length && <p className="muted">No chats here yet.</p>}
        </div>}
        {panel==="pair" && <div className="list">
          <h3>Tailscale</h3>
          {address ? <>
            <p className="line"><i className={online?"connected":""}/>{online?"Connected":"Offline"} · {address}</p>
            {problem && <p>{problem}</p>}
            <button className="row" onClick={()=>call("retry")}>Reconnect</button>
            <button className="row danger" onClick={forget}>Forget this computer</button>
            <p>To revoke access, use Turn off and forget in desktop Settings.</p>
            {online && <button className="row" onClick={()=>setPanel("options")}>Model and conversation settings ›</button>}
          </> : <>
            <ol><li>Connect Tailscale on your phone and PC using the same account.</li>
              <li>Open desktop Settings, find Android phone and choose Pair phone.</li>
              <li>Enter the address and private code below. Keep the computer awake.</li>
            </ol>
            <label>Computer address<input autoComplete="off" value={ip} placeholder="100.x.x.x" inputMode="decimal" onChange={e=>setIp(e.target.value)}/></label>
            <label>Pairing code<input type="password" autoComplete="off" spellCheck={false} autoCapitalize="none" value={code} placeholder="Eight groups of four" onChange={e=>setCode(e.target.value)}/></label>
            <button className="pill bright" disabled={locked || !ip || !code} onClick={pair}>{busy || "Connect"}</button>
          </>}
          <ReaderSettings update={setReader}/>
          <h3>Dictation</h3>
          <p>Whisper runs in English on this phone. Hold for up to two minutes and release to send the transcript and any attached files. Slide up to cancel. Audio stays on your phone.</p>
        </div>}
        {panel==="options" && <div className="list">
          <label>Desktop model<select value={selectedModel?.id||""} onChange={e=>setModel(e.target.value)}>
            {modelOptions}
          </select></label>
          <label>Thinking<select value={effort} onChange={e=>setEffort(e.target.value)}>
            {effortOptions}
          </select></label>
          <p>Changes apply to your next message. Some models have a fixed thinking level.</p>
          <button className="row" aria-pressed={showThinking} onClick={()=>setShowThinking(!showThinking)}>
            <IBrain/>Show thinking in replies {showThinking && <ICheck/>}
          </button>
          {coding ? <>
            <label>Project access<select value={permission} onChange={e=>setPermission(e.target.value as Permission)}>
              {permissionOptions}
            </select></label>
            <p>{permission==="yolo"?"The AI can run commands and edit selected projects without asking.":"Choose the project folders in the sidebar."}</p>
            <button className="row" onClick={()=>setPanel("projects")}><IFolder/>{names || "Select projects"}</button>
          </> : <>
            <button className="row" aria-pressed={web} onClick={()=>setWeb(!web)}><IGlobe/>Search the web {web && <ICheck/>}</button>
            <p>When enabled, your computer can send queries to search engines and download pages and pictures from their sites.</p>
          </>}
          <button className="pill bright" onClick={()=>setPanel(undefined)}>Done</button>
        </div>}
      </aside>
    </div>}
    {photo && <div className="photo" onClick={()=>zoom(undefined)}>
      <div className="line"><button aria-label="Close picture"><IClose size={23}/></button>
        <button aria-label="Save picture" onClick={e=>{e.stopPropagation();void call("save",photo);}}><IDownload size={23}/></button></div>
      <img src={imageURL(photo.id)} alt={photo.caption||photo.name}/><p>{photo.caption}</p>
    </div>}
    {hint && <button role="status" className="toast" onClick={()=>report("")}>{hint}</button>}
  </main></Reader.Provider>;
}

createRoot(document.getElementById("root")!).render(<App/>);
