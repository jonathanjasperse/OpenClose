import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { createRoot } from "react-dom/client";
import { IArrowUp, IBrain, IChip, IChevron, IClock, ICloud, IShield, ICheck, IClose, ICode, IDrive, IEdit, IFolder, IGlobe, IMicrophone, INew, IPaperclip, IMoon, IPeople, ISettings, ISidebar, IStop, ISun, ITarget, ITasks, ITerminal, ITrash } from "../components/Icons";
import { AgentEye, AgentMark } from "../components/AgentMark";
import type { Chat, LibFile, ModeName, Permission } from "../lib/types";
import { apply, call, subscribe, type Feed, type State, type Update } from "./bridge";
import { Row, type Picture as Pic } from "./Thread";
import { ChatPhoto } from "./ChatPhoto";
import { chatPictures } from "../lib/pictures";
import { Projects } from "./Projects";
import { Ide } from "./Ide";
import { Keyboard, Screen } from "./Screen";
import { Drive } from "./Drive";
import { ContextLength } from "./Model";
import { Skills } from "./Skills";
import { Contacts } from "./Contacts";
import { Box } from "./parts";
import { EditQueued, type Queued } from "./Queued";
import { PageView, PickPage, type PageNews, type SitePage } from "./Page";
import { AskRun, going, runLine, RunOutput, type ToRun } from "./Run";
import { driveNotice } from "./files";
import { codingDefaults, defaultMode, kindOf } from "../lib/mode";
import { goalLine, goalOn } from "../lib/goal";
import { useChatZoom } from "../lib/zoom";
import { closeEnlarged } from "../lib/enlarge";
import { runCalculators } from "../lib/calculator";
import { isLight, setTheme } from "../lib/theme";
import { Reader, ReaderSettings, Player, defaults, read } from "./Reader";
import { readsItself } from "./spoken";
import { UpdateBox, UpdateNotice, UpdateSettings, useUpdate } from "./Update";
import "./mobile.css";
import "../styles/diagram-light.css";
import "../styles/shared.css";
import "../styles/code.css";
import "./ide.css";
import "./wide.css";

declare global { interface Window { goBack?:()=>boolean } }
type Panel = "pair" | "options" | "projects" | "chats" | "queue" | "skills" | "contacts";
const kinds:ModeName[]=["chat","coding","agent"];
type Draft = {text:string; files:LibFile[]; folders:string[]};
const empty: Draft={text:"",files:[],folders:[]};
function ChatIcon() {
  return <svg width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinejoin="round"><path d="M21 11.5a9 9 0 0 1-13 8L3 21l1.5-5A9 9 0 1 1 21 11.5Z"/></svg>;
}
function ScreenIcon() {
  return <svg width="23" height="23" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round"><rect x="2.5" y="4" width="19" height="13" rx="2"/><path d="M8.5 20.5h7M12 17v3.5"/></svg>;
}
/** Whether there is room for the list of chats beside a chat. */
function useRoomy() {
  const [query]=useState(()=>matchMedia("(min-width:1000px)"));
  const [roomy,setRoomy]=useState(query.matches);
  useEffect(()=>{
    const change=()=>setRoomy(query.matches);
    query.addEventListener("change",change);return ()=>query.removeEventListener("change",change);
  },[query]);
  return roomy;
}
function App() {
  // The app marks the page before it loads (MainActivity.java).
  const [light,setLight]=useState(isLight);
  const [reader,setReader]=useState(defaults);
  const [address,setAddress]=useState("");
  const [ip,setIp]=useState("");
  const [code,setCode]=useState("");
  const [online,setOnline]=useState(false);
  const [problem,setProblem]=useState("");
  const [data,setData]=useState<State>();
  const [feed,setFeed]=useState<Feed>({});
  const [opened,setPanel]=useState<Panel>();
  const [filter,setFilter]=useState("");
  const [ticked,setTicked]=useState<Set<string>>(); // the chats chosen to delete
  const [sure,setSure]=useState(false);             // asking before they go
  const [picked,setPicked]=useState(""); // a model on its way to being the one in use
  const [showThinking,setShowThinking]=useState(true);
  const [web,setWeb]=useState(false);
  const [efforts,setEfforts]=useState<Record<string,string>>({});
  const [permissions,setPermissions]=useState<Record<string,Permission>>({});
  const [aims,setAims]=useState<Record<string,boolean>>({}); // whether the agent keeps working on a goal
  const [kind,setKind]=useState<ModeName>("chat");
  // The computer's screen takes the place of the chat.
  const [screen,setScreen]=useState(false);
  const [drive,setDrive]=useState(false); // in its place too, never both
  const [shared,setShared]=useState(0);   // files from another app, on their way to Drive
  const driveBack=useRef<(()=>boolean)|undefined>(undefined);
  // The code editor takes the whole screen. The projects opened in it keep
  // their tabs, and what isn't saved yet, while the chat is in front.
  const [editors,setEditors]=useState<string[]>([]);
  const [editor,setEditor]=useState("");
  // A tablet on its side keeps the list of chats beside the chat. Whatever else
  // is opened takes the list's place until it is closed.
  const roomy=useRoomy();
  const [folded,setFolded]=useState(false);
  const docked=roomy && !folded && !editor && !screen && !drive;
  const resting:Panel|undefined=docked?(address?"chats":"pair"):undefined;
  const panel=opened ?? resting;
  const projectsBack=useRef<(()=>boolean)|undefined>(undefined);
  const editorBack=useRef<(()=>boolean)|undefined>(undefined);
  const [full,fullScreen]=useState(false);
  const [control,setControl]=useState(false); // of its mouse and keyboard
  const setFull=(on:boolean)=>{fullScreen(on);void call("fullscreen",{on});};
  const [chats,setChats]=useState<(Chat|undefined)[]>([]);
  const [drafts,setDrafts]=useState<Record<string,Draft>>({});
  const [keyboard,setKeyboard]=useState(false);
  const [photo,zoom]=useState<Pic>();
  const [leaving,setLeaving]=useState(false); // asks before the pairing is forgotten
  const [rewrite,setRewrite]=useState<Queued>(); // a queued message being changed
  const [asking,setAsking]=useState<{message:string;commands:string[]}>(); // before a command runs
  const [output,setOutput]=useState<{chat:string;start?:ToRun}>(); // of one on the computer
  const [picking,setPicking]=useState<{link?:string}>(); // a page of a project to open
  const [page,setPage]=useState<SitePage>();
  const [pageNews,setPageNews]=useState<PageNews>({});
  const [pageFull,setPageFull]=useState(false);
  const [busy,setBusy]=useState("");
  const [voice,setVoice]=useState<""|"record"|"decode">("");
  const [hint,report]=useState("");
  const update=useUpdate(report);
  const [below,setBelow]=useState(false);
  const scroll=useRef<HTMLDivElement>(null);
  const size=useChatZoom(scroll,false);
  const field=useRef<HTMLTextAreaElement>(null);
  const sticky=useRef(true);
  const holding=useRef<number|null>(null);
  const initial=useRef(true);
  const selection=useRef(["","",""]);
  const revisions=useRef([0,0,0]);
  const coding=kind==="coding",agent=kind==="agent";
  const mode=kinds.indexOf(kind);
  const reading=useRef({auto:false,mode:0});
  reading.current={auto:reader.auto && !voice,mode};
  const chat=chats[mode];
  const id=chat?.id || "";
  const modeKey="new-"+kind;
  const key=id || modeKey;
  const draft=drafts[key] ?? {...empty,folders:chat?.folders ?? []};
  const live=feed[id];
  const queue=data?.queues?.[id];
  const queueing=!!(live || queue);
  const ran=coding?data?.runs?.chats[id]:undefined;
  const stateVersion=useRef(0);
  const locked=!!voice || !!busy;
  const projects=data?.projects ?? [];
  const names=projects.filter(p=>draft.folders.includes(p.id)).map(p=>p.name).join(", ");
  // One model is in use at a time, the same one here and on the computer.
  const selectedModel=[picked,data?.model,data?.engine.modelId]
    .map(choice=>data?.models.find(m=>m.id===choice)).find(Boolean) ?? data?.models[0];
  const defaultEffort=defaultMode(kind).effort;
  // The computer keeps the thinking level of each chat. An older version of it
  // doesn't, and a new chat isn't there yet: those are kept here.
  const effort=chat?.effort ?? efforts[key] ?? defaultEffort;
  const permission=permissions[key] ?? codingDefaults.permission;
  const goal=agent?data?.goals?.[id]:undefined;
  const aim=agent && (aims[key] ?? goalOn(goal));
  async function setEffort(value:string){
    if(chat?.effort===undefined){setEfforts(prev=>({...prev,[key]:value}));return;}
    put(mode,{...chat,effort:value});
    try {await call("effort",{id,effort:value});}
    finally {void reload(mode,id);}
  }
  async function setCodingWeb(on:boolean){
    setData(d=>d && {...d,codingWeb:on});
    try {await call("search",{on});}
    catch(e) {report((e as Error).message);}
    finally {void refresh();}
  }
  // While you type to a coding chat, the computer reads what comes before the
  // message, so that the reply starts sooner.
  const typing=coding && online && data?.codingWeb!==undefined && !queueing && !!draft.text.trim() && draft.folders.length>0;
  const typedIn=[id,permission,...draft.folders].join(" ");
  useEffect(()=>{
    if(!typing || !selectedModel)return;
    const soon=setTimeout(()=>void call("ahead",{coding,chatId:id,modelId:selectedModel.id,permission,effort,folders:draft.folders}).catch(()=>{}),300);
    return ()=>clearTimeout(soon);
  },[typing,typedIn,selectedModel?.id]);
  const setPermission=(value:Permission)=>setPermissions(prev=>({...prev,[key]:value}));

  function edit(project:string){
    setPanel(undefined);setKeyboard(false);
    setEditors(list=>list.includes(project)?list:[...list,project]);
    setEditor(project);
  }
  function askAbout(project:string,text:string){
    patch({text:[draft.text.trim(),text].filter(Boolean).join("\n\n"),folders:draft.folders.includes(project)?draft.folders:[...draft.folders,project].slice(-8)});
    setEditor("");setKeyboard(true);
  }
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
  async function setModel(value:string){
    setPicked(value);
    // An older version on the computer loads it with the next message.
    if(data?.models[0]?.context===undefined)return;
    try {await call("model",{id:value});await refresh();}
    finally {setPicked(p=>p===value?"":p);}
  }
  function switchLook(){
    setTheme(light?"dark":"light");setLight(!light);
    void call("look",{light:!light});
  }
  function put(index:number,c?:Chat){
    setChats(cs=>{const n=cs.slice();n[index]=c;return n;});
  }
  async function reload(index:number,chatID:string) {
    if (!chatID) return;
    const serial=++revisions.current[index];
    const c=await call<Chat>("chat",{id:chatID});
    if (serial===revisions.current[index] && selection.current[index]===chatID) put(index,c);
    return c;
  }
  function choose(chatID=""){
    if(locked)return;
    setScreen(false);setDrive(false);
    selection.current[mode]=chatID;
    put(mode);setPanel(undefined);sticky.current=true;setFilter("");
    if(chatID) {
      setBusy("Opening chat…");
      void reload(mode,chatID).finally(()=>setBusy(""));
    } else {
      setEfforts(prev=>({...prev,[modeKey]:defaultEffort}));
      setAims(prev=>({...prev,[modeKey]:false}));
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
      if(type==="page")setPageNews(payload);
      if(type==="offline"){setOnline(false);setProblem(payload);}
      if(type==="shared"){setShared(payload);setPanel(undefined);setScreen(false);setDrive(true);}
      if(type==="transfers" || type==="fetch")driveNotice(type,payload);
      if(type!=="event")return;
      const e=payload as Update;
      if(e.type==="drive"){driveNotice("changed",e.text);return;}
      if(e.type==="ping")return;
      if(e.type==="refresh"){
        void refresh();
        selection.current.forEach((k,i)=>{if(k && e.chatId===k) void reload(i,k);});
        return;
      }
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
        selection.current.forEach((k,i)=>{
          if(!k || (e.type!=="sync" && e.chatId!==k))return;
          const saved=reload(i,k);
          if(e.type==="done")void saved.then(c=>{
            const m=c?.messages.find(m=>m.id===e.messageId);
            const {auto,mode}=reading.current;
            // The app may be off the screen by now, which is no reason to complain.
            if(auto && mode===i && selection.current[i]===k && m && readsItself(m))read(m).catch(()=>{});
          });
        });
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
      if(update.asking)update.setAsking(false);
      else if(leaving)setLeaving(false);
      else if(rewrite)leaveQueued();
      else if(pageFull)setPageFull(false);
      else if(page)void call("pageBack").then(went=>{if(!went)setPage(undefined);});
      else if(picking)setPicking(undefined);
      else if(asking)setAsking(undefined);
      else if(output)setOutput(undefined);
      else if(photo)zoom(undefined);
      else if(sure)setSure(false);
      else if(ticked)setTicked(undefined);
      else if(projectsBack.current?.()){/* closed what was open in there */}
      else if(opened && opened!==resting)setPanel(undefined);
      else if(voice)cancel();
      else if(full)setFull(false);
      else if(editor){if(!editorBack.current?.())setEditor("");}
      else if(drive){if(!driveBack.current?.())setDrive(false);}
      else if(screen)setScreen(false);
      else if(keyboard)setKeyboard(false);
      else return false;
      return true;
    };
    return ()=>{delete window.goBack;};
  });
  // Pictures are looked at over black, also behind the phone's clock.
  useEffect(()=>{
    if(!light || !photo)return;
    void call("bars",{light:false});return ()=>void call("bars",{light:true});
  },[light,photo]);
  useEffect(()=>{if(keyboard) field.current?.focus();},[keyboard]);
  useEffect(()=>{if(panel!=="chats"){setTicked(undefined);setSure(false);}},[panel]);
  useEffect(()=>{if(online && (panel==="chats" || panel==="projects" || panel==="options"))void refresh();},[panel,online]);
  useLayoutEffect(()=>{
    const el=scroll.current;
    if(!el)return;
    function follow(){ if(sticky.current && el) el.scrollTop=el.scrollHeight; }
    setBelow(false);
    follow();
    const observer=new ResizeObserver(follow);
    observer.observe(el);observer.observe(el.firstElementChild!);
    return ()=>observer.disconnect();
  },[id,coding,online,screen,drive]);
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
    setLeaving(false);
    await call("forget");stateVersion.current++;initial.current=true;
    setAddress("");setOnline(false);setProblem("");setData(undefined);
    setEditors([]);setEditor("");setFeed({});setChats([]);selection.current=["","",""];setDrafts({});setIp("");setCode("");
    setPermissions({});setEfforts({});setAims({});setPicked("");setWeb(false);
  }
  async function attach(){
    if(!online){setPanel("pair");return;}
    setBusy("Attaching file…");
    try {
      const file=await call<LibFile|false>("attach");
      if(file)patch({files:[...draft.files,file]});
    } finally {setBusy("");}
  }
  async function changeGoal(what:"pause"|"go"|"end"){
    const goals=await call<State["goals"]>("goal",{id,do:what});
    setData(d=>d && {...d,goals});
  }
  async function setAim(on:boolean){
    setAims(prev=>({...prev,[key]:on}));
    if(!on && goal)await changeGoal("end");
  }
  function tick(chatID:string){
    if(!data?.goals){report("Update OpenClose on your computer to delete chats from your phone.");return;}
    const next=new Set(ticked);
    if(!next.delete(chatID))next.add(chatID);
    setTicked(next.size?next:undefined);
  }
  async function deleteTicked(){
    const ids=[...ticked!];
    setSure(false);setBusy("Deleting…");
    try {
      await call("delete",{ids});
      setTicked(undefined);
      selection.current.forEach((k,i)=>{if(ids.includes(k)){selection.current[i]="";put(i);}});
      setData(d=>d && {...d,chats:d.chats?.filter(c=>!ids.includes(c.id)) ?? null});
    } finally {setBusy("");void refresh();}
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
  const runnable=projects.filter(p=>chat?.folders?.includes(p.id));
  const openPageNow=(link?:string)=>{
    if(!online)report("Reconnect to open pages from your computer.");
    else if(data?.pages===undefined)report("Update OpenClose on your computer to open its pages here.");
    else if(!data.pages)report("To open pages here, turn on “Open project pages on your phone” in OpenClose on your computer, in Settings under Android phone.");
    else {setPanel(undefined);setPicking({link});}
  };
  const openPageRef=useRef(openPageNow);
  openPageRef.current=openPageNow;
  useEffect(()=>{
    const tapped=(e:Event)=>openPageRef.current((e as CustomEvent<string>).detail);
    window.addEventListener("computer-page",tapped);return ()=>window.removeEventListener("computer-page",tapped);
  },[]);
  const askRunNow=(message:string,commands:string[])=>{
    if(!online)report("Reconnect to run commands on your computer.");
    else if(!data?.runs?.on)report("To run commands from here, turn on “Run commands from your phone” in OpenClose on your computer, in Settings under Android phone.");
    else if(!runnable.length)report("This chat’s project folder is no longer in OpenClose. Add it again under Projects.");
    else setAsking({message,commands});
  };
  const askRunRef=useRef(askRunNow);
  askRunRef.current=askRunNow;
  const askRun=useCallback((message:string,commands:string[])=>askRunRef.current(message,commands),[]);
  async function sendNow(message:string){
    if(!data?.queueNow){report("Update OpenClose on your computer to send queued messages right away.");return;}
    setBusy("Sending…");report("");sticky.current=true;
    try {
      await call("queue",{id,now:message});
      setPanel(undefined);
    } finally {setBusy("");void refresh();}
  }
  async function editQueued(m:{id:string;files:number}){
    if(!data?.queueEdit){report("Update OpenClose on your computer to edit queued messages.");return;}
    setBusy("Opening message…");report("");
    try {
      const {text}=await call<{text:string}>("queue",{id,edit:m.id});
      setRewrite({chat:id,id:m.id,text,files:m.files});
    } finally {setBusy("");void refresh();}
  }
  function leaveQueued(){
    if(!rewrite)return;
    setRewrite(undefined);
    // Lets go of it. Without a connection the computer does that by itself.
    void call("queue",{id:rewrite.chat,save:rewrite.id,text:rewrite.text}).catch(()=>{});
  }
  async function saveQueued(text:string){
    setBusy("Saving…");
    try {
      const saved=await call<boolean>("queue",{id:rewrite!.chat,save:rewrite!.id,text});
      setRewrite(undefined);
      if(!saved && text!==rewrite!.text){
        patch({text:[draft.text.trim(),text].filter(Boolean).join("\n\n")});
        setPanel(undefined);setKeyboard(true);
        report("Your computer already sent this message as it was. Your new text is in the message box.");
      }
    } finally {setBusy("");void refresh();}
  }
  async function send(text=draft.text,redo=false){
    if(!redo && !text.trim() && !draft.files.length)return;
    if(!online){report("Reconnect to send your draft.");return;}
    if(!selectedModel){report("Choose an installed model on the computer first.");return;}
    if(coding && !draft.folders.length){setPanel("projects");return;}
    if(agent && data && !data.goals){report("Update OpenClose on your computer to use agent mode.");return;}
    if(queueing && data && !data.queues){
      report("Update OpenClose on your computer to queue messages.");
      setKeyboard(true);return;
    }
    setBusy(queueing?"Queuing…":"Sending…");sticky.current=true;
    try {
      const result=await call<{id:string;queued?:string}>("send",{
        chatId:id,text,attachmentIds:draft.files.map(f=>f.id),webSearch:kind==="chat" && web,
        modelId:selectedModel?.id ?? "",regenerate:redo,coding,agent,goal:aim,permission,effort,folders:coding?draft.folders:[],
      });
      selection.current[mode]=result.id;
      if(!id) {
        setEfforts(prev=>({...prev,[result.id]:effort}));
        setPermissions(prev=>({...prev,[result.id]:permission}));
      }
      // From here on the computer says whether there is a goal.
      if(agent)setAims(({[key]:_,...others})=>others);
      if(!redo)setDrafts(d=>({...d,[key]:{...empty,folders:draft.folders},[result.id]:{...empty,folders:draft.folders}}));
      void refresh();
      if(result.queued)report("Queued on your computer");
      else await reload(mode,result.id).catch(()=>report("Sent. Reopen the chat to refresh it."));
      // Only now, so that it doesn't jump back before the chat is here.
      if(!id)setEfforts(({[modeKey]:_,...others})=>others);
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
  const visible=(data?.chats ?? []).filter(c=>kindOf(c)===kind && (c.title+" "+c.preview).toLowerCase().includes(filter.toLowerCase()));
  const engine=data?.engine;
  const nameOf=(id?:string)=>data?.models.find(m=>m.id===id)?.name ?? "the model";
  const loading=engine?.next ? nameOf(engine.next)+" loads after this reply" : engine?.status==="loading" ? engine.message || "Loading "+nameOf(engine.modelId)+"…" :
    engine?.status==="error" ? "The model couldn't start. Try another one." : "";
  const subtitle=online ? loading || (coding ? names || "Select a project" : !data ? "Loading models…" : selectedModel ? (selectedModel.where ? "Uses "+selectedModel.where : "Connected to desktop") : "Choose a model on your PC") : address ? "Reconnecting…" : "Pair your computer";
  const showSettings=()=>setPanel(online?"options":"pair");
  const switchMode=(next:ModeName)=>{sticky.current=true;setKind(next);setScreen(false);setDrive(false);setFilter("");};
  const openList=()=>{
    if(roomy && !screen){setPanel(undefined);setFolded(!folded);return;}
    setFilter("");setPanel(online?"chats":"pair");
  };
  const openProjects=()=>setPanel(online?"projects":"pair");
  const msgs=chat?.messages ?? [];

  const local=data?.models.filter(m=>!m.where),away=data?.models.filter(m=>m.where);
  const modelOptions=!away?.length ? local?.map(m=><option key={m.id} value={m.id}>{m.name}</option>) : <>
    {!!local?.length && <optgroup label="On your computer">{local.map(m=><option key={m.id} value={m.id}>{m.name}</option>)}</optgroup>}
    {[...new Set(away.map(m=>m.where))].map(where=><optgroup key={where} label={"On "+where}>{away.filter(m=>m.where===where).map(m=><option key={m.id} value={m.id}>{m.name}</option>)}</optgroup>)}
  </>;
  const effortOptions=<>
    <option value="auto">Automatic</option><option value="off">Off</option><option value="low">Low</option>
    <option value="medium">Medium</option><option value="high">High</option>
  </>;
  const permissionOptions=<>
    <option value="ask">Ask before changes</option><option value="read">Read only</option>
    <option value="yolo">Full auto · Allow edits and runs</option>
  </>;

  const aimOptions=<>
    <option value="once">Reply and stop</option><option value="goal">Work on a goal until it is reached</option>
  </>;

  const audio=useMemo(()=>({state:reader,disabled:!!voice}),[reader,voice]);
  return <Reader.Provider value={audio}><main className={editor?"editing":screen?(full?"desktop full":"desktop"):drive?"":docked?"chatting docked":"chatting"}>
    {editors.map(e=>projects.find(p=>p.id===e)).map(p=>p && <Ide key={p.id} project={p} projects={projects} hidden={editor!==p.id} online={online} saves={!!data?.editor}
      changed={data} back={editorBack} change={edit} leave={()=>setEditor("")} ask={text=>askAbout(p.id,text)} say={report}/>)}
    {!editor && !full && !drive && <header>
      <button aria-label={docked?"Close sidebar":"Open sidebar"} onClick={openList} disabled={locked}><ISidebar size={23}/></button>
      <button className="heading" onClick={showSettings} disabled={locked}>
        <b>{screen?"Computer screen":chat?.title || (coding?"Coding":agent?"Agent":"OpenClose")}</b>
        <small><i className={online?"connected":""}/>{screen && online?(control?"You can click and type":"View only"):subtitle}</small>
      </button>
      {coding && !screen && online && draft.folders.length>0 && <button className={data?.pages===undefined?"":"spare"} aria-label="Open the code editor" disabled={locked} onClick={()=>edit(draft.folders.find(f=>editors.includes(f)) ?? draft.folders[0])}><ICode size={22}/></button>}
      {coding && !screen && online && draft.folders.length>0 && data?.pages!==undefined && <button aria-label="Open the project’s page" disabled={locked} onClick={()=>openPageNow()}><IGlobe size={22}/></button>}
      <button className="new-chat" aria-label="New chat" onClick={()=>choose()} disabled={locked}><INew size={22}/></button>
    </header>}
    {editor ? null : drive ? <Drive online={online} address={address} problem={problem} back={driveBack} connection={()=>setPanel("pair")} say={report} shared={shared} tookShared={()=>setShared(0)}/>
      : screen ? <Screen online={online} full={full} setFull={setFull} control={control} setControl={setControl} say={report}/> : <div className="thread" ref={scroll} onScroll={e=>{
      const s=e.currentTarget;sticky.current=s.scrollHeight-s.clientHeight-s.scrollTop<65;setBelow(!sticky.current);
    }} onClickCapture={e=>{
      // The sources open below their button, which stays in view.
      if((e.target as Element).closest(".sources"))sticky.current=false;
    }}>
      <div className="messages" style={{zoom:size}} key={online?"online":"offline"}>
        {!msgs.length && !live && <div className="empty">
          {agent && <AgentEye size={76}/>}
          <h1>{!address?"Connect OpenClose":coding?(names || "Choose a project"):agent?"What should I do for you?":"What’s on your mind?"}</h1>
          {!online ? <>
            <p>{problem || (address?"Connecting to "+address:"Pair with your desktop over Tailscale to start a chat.")}</p>
            <button className="pill" onClick={()=>setPanel("pair")} disabled={locked}>{address?"Connection settings":"Pair computer"}</button>
          </> : coding && !names ? <button className="pill" onClick={openProjects} disabled={locked}><IFolder/>Projects</button> :
            <p>{coding?"Ask about the code or describe a change.":agent?(data && !data.goals?"Update OpenClose on your computer to use agent mode.":
              data?.gmail===false?"It finds files on your computer and searches the web. To let it send emails, connect Gmail in agent mode on your computer.":
              "“Find the March invoice in my downloads and email it to Stefan.”"):"Hold to talk or switch to the keyboard."}</p>}
        </div>}
        {msgs.map((m,i)=><Row key={m.id} m={m} chat={id} kind={kind} thinking={showThinking} zoom={zoom}
          code={coding && data?.runs?(data.runs.windows?"word-run-windows":"word-run"):undefined} run={askRun}
          redo={kind==="chat" && !queueing && i===msgs.length-1 && !locked ? ()=>send("",true):undefined}/>)}
        {live && !msgs.some(m=>m.id===live.id) && <Row key={live.id} m={live} chat={id} live kind={kind} thinking={showThinking} zoom={zoom}/>}
      </div>
    </div>}
    {below && !editor && !screen && !drive && <button className="down" aria-label="Latest message" onClick={()=>{sticky.current=true;scroll.current?.scrollTo(0,scroll.current.scrollHeight);}}>↓</button>}
    {!full && !editor && <footer>
      <Player/>
      <UpdateNotice update={update}/>
      {address && !online && !drive && <button className="lost" onClick={()=>setPanel("pair")}>Disconnected · Check Tailscale</button>}
      {!screen && !drive && <>{online && goal && <div className="waiting goal">
        <span><b>{goal.text}</b><small>{goalLine(goal)}</small></span>
        {goal.state==="waiting" && <button disabled={locked} onClick={()=>changeGoal("go")}>Look now</button>}
        {goal.state==="paused" && <button disabled={locked} onClick={()=>changeGoal("go")}>Go on</button>}
        {(goal.state==="working" || goal.state==="waiting") && <button disabled={locked} onClick={()=>changeGoal("pause")}>Pause</button>}
        <button aria-label={goal.state==="done"?"Hide the goal":"End the goal"} disabled={locked} onClick={()=>setAim(false)}><IClose size={16}/></button>
      </div>}
      {online && ran && <div className="waiting ran">
        <button onClick={()=>setOutput({chat:id})}><ITerminal size={16}/><span>{runLine(ran)}</span></button>
        {!going(ran.state) && <button aria-label="Forget this command" onClick={()=>call("endrun",{id,forget:true})}><IClose size={16}/></button>}
      </div>}
      {online && queueing && <div className="waiting">
        {queue ? <button disabled={locked} onClick={()=>setPanel("queue")}>
          {queue.paused?"Queue paused · ":""}{queue.items.length} queued <IChevron size={15}/>
        </button> : <span>Next message will queue</span>}
        {/* With more waiting, the list shows which one goes. */}
        {queue?.items.length===1 && <button disabled={locked} onClick={()=>sendNow(queue.items[0].id)}>Send now</button>}
        {live && <button className="stop" disabled={locked} onClick={()=>call("stop",{id})}><IStop size={16}/>Stop reply</button>}
      </div>}
      {online && <div className="quick">
        <label>{selectedModel?.where?<ICloud size={16}/>:<IChip size={15}/>}<span>{selectedModel?.name || (data?"No models":"Loading…")}</span><IChevron size={12}/>
          <select aria-label="Model" disabled={locked || !selectedModel} value={selectedModel?.id || ""} onChange={e=>setModel(e.target.value)}>{modelOptions}</select>
        </label>
        <label className={effort && effort!=="off"?"thinking-on":""}><IBrain size={16}/>
          <span>{kind==="chat"?"Thinking · ":""}{effort ? effort[0].toUpperCase()+effort.slice(1) : "Auto"}</span><IChevron size={12}/>
          <select aria-label="Thinking" disabled={locked} value={effort} onChange={e=>setEffort(e.target.value)}>{effortOptions}</select>
        </label>
        {coding && <label><IShield size={15}/><span>{permission==="ask"?"Ask":permission==="read"?"Read only":"Full auto"}</span><IChevron size={12}/>
          <select aria-label="Coding permissions" disabled={locked} value={permission} onChange={e=>setPermission(e.target.value as Permission)}>{permissionOptions}</select>
        </label>}
        {agent && <label>{aim?<ITarget size={15}/>:<IStop size={13}/>}<span>{aim?"Goal":"Reply"}</span><IChevron size={12}/>
          <select aria-label="When it stops" disabled={locked} value={aim?"goal":"once"} onChange={e=>setAim(e.target.value==="goal")}>{aimOptions}</select>
        </label>}
      </div>}
      {draft.files.length>0 && <div className="chips">{draft.files.map(f=><button className="chip" key={f.id} disabled={locked}
        onClick={()=>patch({files:draft.files.filter(a=>a.id!==f.id)})}>{f.name}<IClose/></button>)}</div>}
      {keyboard ? <div className="compose">
        <button aria-label="Attach file" disabled={locked} onClick={attach}><IPaperclip size={21}/></button>
        <textarea rows={1} placeholder={queueing?"Queue a message":coding?"Ask about your project":aim && !goalOn(goal)?"What should it work on?":agent?"What should the agent do?":"Message OpenClose"} ref={field} value={draft.text}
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
          <IMicrophone size={40}/><span>{voice==="record"?(queueing?"Release to queue":"Release to send")+" · Slide up to cancel":voice==="decode"?"Transcribing on your phone…":busy || (queueing?"Hold to queue":draft.text?"Hold to add and send":"Hold to talk")}</span>
        </button>
      </div>}</>}
      <nav>
        <button aria-label="Settings" disabled={locked} onClick={()=>setPanel("pair")}><ISettings size={23}/></button>
        <div className="modes">
          <button aria-label="Chat" disabled={locked} aria-pressed={kind==="chat" && !screen && !drive} onClick={()=>switchMode("chat")}><ChatIcon/>Chat</button>
          <button aria-label="Code" disabled={locked} aria-pressed={coding && !screen && !drive} onClick={()=>switchMode("coding")}><ICode size={24}/>Code</button>
          <button aria-label="Agent" disabled={locked} aria-pressed={agent && !screen && !drive} onClick={()=>switchMode("agent")}><AgentMark size={24}/>Agent</button>
          <button aria-label="Screen" disabled={locked} aria-pressed={screen} onClick={()=>{setKeyboard(false);setDrive(false);setScreen(true);}}><ScreenIcon/>Screen</button>
          <button aria-label="Drive" disabled={locked} aria-pressed={drive} onClick={()=>{setKeyboard(false);setScreen(false);setDrive(true);}}><IDrive size={23}/>Drive</button>
        </div>
        {screen || drive ? <span className="gap"/> : coding ? <button aria-label="Projects" disabled={locked} onClick={openProjects}><IFolder size={23}/></button> :
          agent ? <button aria-label="Contacts" disabled={locked} onClick={()=>setPanel(online?"contacts":"pair")}><IPeople size={23}/></button> :
          <button aria-label="Web search" disabled={locked} aria-pressed={web} onClick={()=>{setWeb(!web);report(web?"Web search off":"Web search on");}}><IGlobe size={22}/></button>}
      </nav>
    </footer>}

    {panel && <div className={docked?"dock":"shade"} onClick={docked?undefined:()=>setPanel(undefined)}>
      <aside onClick={e=>e.stopPropagation()}>
        {ticked ? <div className="line choose">
          <button aria-label="Cancel selection" onClick={()=>setTicked(undefined)}><IClose size={22}/></button>
          <h2>{ticked.size} selected</h2>
          <button aria-label="Select all" onClick={()=>setTicked(new Set(visible.map(c=>c.id)))}><ITasks size={21}/></button>
          <button className="pill danger" disabled={locked || !online} onClick={()=>setSure(true)}><ITrash size={18}/>{busy || "Delete"}</button>
        </div> : <div className="line"><h2>{panel==="queue"?"Message queue":panel==="pair"?"Settings":panel==="options"?"Conversation":panel==="skills"?"Skills":panel==="contacts"?"Contacts":coding?"Code":agent?"Agent":"Chats"}</h2>
          {panel!==resting && <button aria-label="Close" onClick={()=>setPanel(undefined)}><IClose size={23}/></button>}</div>}
        {panel==="queue" && <div className="list">
          {!queue ? <p>No messages waiting in this chat.</p> : <>
            <p>{queue.paused || "Your computer sends these in order after each reply, even when your phone is locked. Send now stops the reply being written."}</p>
            {queue.paused && <button className="pill bright" disabled={locked || !online} onClick={()=>changeQueue()}>Resume queue</button>}
            {queue.items.map((m,i)=><div className="pending" key={m.id}>
              <div><small>#{i+1}{m.files>0 && " · "+m.files+(m.files===1?" file":" files")}</small>
                <div>{m.preview || "Attachment"}</div>
                <button className="pill" aria-label={"Send message "+(i+1)+" now"} disabled={locked || !online} onClick={()=>sendNow(m.id)}>Send now</button></div>
              <button aria-label={"Edit message "+(i+1)} disabled={locked || !online} onClick={()=>editQueued(m)}><IEdit size={19}/></button>
              <button aria-label={"Remove message "+(i+1)} disabled={locked || !online} onClick={()=>changeQueue(m.id)}><IClose size={20}/></button>
            </div>)}
          </>}
        </div>}
        {coding && !ticked && (panel==="chats" || panel==="projects") && <div className="modes tabs">
          <button aria-pressed={panel==="chats"} onClick={()=>setPanel("chats")}>Chats</button>
          <button aria-pressed={panel==="projects"} onClick={()=>setPanel("projects")}>Projects</button>
        </div>}
        {panel==="projects" && <Projects items={projects} selected={draft.folders} change={folders=>patch({folders})} open={edit} place={data?.newProjectIn} back={projectsBack} refresh={refresh} report={report}/>}
        {panel==="chats" && <div className="list">
          <div className="find"><input type="search" value={filter} onChange={e=>setFilter(e.target.value)} placeholder="Find a chat"/>
            {!ticked && <button className="pill" aria-label={"New "+(coding?"coding ":agent?"agent ":"")+"chat"} onClick={()=>choose()}><INew size={17}/>New</button>}</div>
          {[{id:"",name:"Recent"}, ...groups.filter(g=>kindOf(g)===kind)].map(g=>{
            const list=visible.filter(c=>(c.folder||"")===g.id);
            if(!list.length)return null;
            return <section className="chats" key={g.id}><h3>{g.id?<IFolder size={16}/>:<IClock size={16}/>}<span>{g.name}</span></h3>
              {list.map(c=><button className="row chat-row" key={c.id} onClick={()=>ticked?tick(c.id):choose(c.id)}
                {...(ticked?{role:"checkbox","aria-checked":ticked.has(c.id)}:{"aria-pressed":id===c.id})}
                onContextMenu={e=>{e.preventDefault();if(!locked && !ticked?.has(c.id))tick(c.id);}}>
                {ticked && <span className="box-tick">{ticked.has(c.id) && <ICheck/>}</span>}{feed[c.id] && <i className="writing"/>}<span>{c.title || "Untitled"}</span><small>{goalOn(data?.goals?.[c.id]) && goalLine(data!.goals![c.id])}{data?.queues?.[c.id] && (data.queues[c.id].paused?" Queue paused":" "+data.queues[c.id].items.length+" queued")}</small>
              </button>)}</section>;
          })}
          {data && !visible.length && <p className="muted">{filter?"No chat matches that.":"No chats here yet."}</p>}
          {visible.length>0 && !ticked && <p className="muted">Hold a chat to select and delete.</p>}
        </div>}
        {panel==="contacts" && <Contacts changed={data} online={online} say={report}/>}
        {panel==="skills" && <Skills changed={data} online={online} say={report}/>}
        {panel==="pair" && <div className="list">
          <h3>Tailscale</h3>
          {address ? <>
            <p className="line"><i className={online?"connected":""}/>{online?"Connected":"Offline"} · {address}</p>
            {problem && <p>{problem}</p>}
            <button className="row" onClick={()=>call("retry")}>Reconnect</button>
            <button className="row danger" onClick={()=>setLeaving(true)}>Forget this computer</button>
            <p>To revoke access, use Turn off and forget in desktop Settings.</p>
            {online && <button className="row" onClick={()=>setPanel("options")}>Model and conversation settings ›</button>}
            {online && <button className="row" onClick={()=>setPanel("skills")}>Skills ›</button>}
          </> : <>
            <ol><li>Connect Tailscale on your phone and PC using the same account.</li>
              <li>Open desktop Settings, find Android phone and choose Pair phone.</li>
              <li>Enter the address and private code below. Keep the computer awake.</li>
              <li>If Android asks about devices nearby, allow it. OpenClose only connects to your computer.</li>
            </ol>
            <label>Computer address<input autoComplete="off" value={ip} placeholder="100.x.x.x" inputMode="decimal" onChange={e=>setIp(e.target.value)}/></label>
            <label>Pairing code<input type="password" autoComplete="off" spellCheck={false} autoCapitalize="none" value={code} placeholder="Eight groups of four" onChange={e=>setCode(e.target.value)}/></label>
            <button className="pill bright" disabled={locked || !ip || !code} onClick={pair}>{busy || "Connect"}</button>
          </>}
          <h3>Look</h3>
          <button className="row" role="switch" aria-checked={light} onClick={switchLook}>{light?<IMoon/>:<ISun/>}{light?"Switch to dark mode":"Switch to light mode"}</button>
          <ReaderSettings update={setReader}/>
          <UpdateSettings update={update}/>
          <h3>Dictation</h3>
          <p>Whisper runs in English on this phone. Hold for up to two minutes and release to send the transcript and any attached files. Slide up to cancel. Audio stays on your phone.</p>
        </div>}
        {panel==="options" && <div className="list">
          <label>Model<select value={selectedModel?.id||""} onChange={e=>setModel(e.target.value)}>
            {modelOptions}
          </select></label>
          <label>Thinking<select value={effort} onChange={e=>setEffort(e.target.value)}>
            {effortOptions}
          </select></label>
          <p>{selectedModel?.where ? "This model runs on "+selectedModel.where+", not on your computer. What is in the chat is sent there, with the files the AI reads. Servers and services are set in Settings on your computer." :
            "The model is the one in use on your computer, and choosing another loads it there. If a reply is being written, that finishes first."} Some models have a fixed thinking level.</p>
          {selectedModel?.context!==undefined && !selectedModel.where && <ContextLength key={selectedModel.id} id={selectedModel.id} saved={selectedModel.context}
            disabled={locked || !online || !!picked} writing={Object.keys(feed).length>0} done={refresh} say={report}/>}
          <button className="row" aria-pressed={showThinking} onClick={()=>setShowThinking(!showThinking)}>
            <IBrain/>Show thinking in replies {showThinking && <ICheck/>}
          </button>
          {coding ? <>
            <label>Project access<select value={permission} onChange={e=>setPermission(e.target.value as Permission)}>
              {permissionOptions}
            </select></label>
            <p>{permission==="yolo"?"The AI can run commands and edit selected projects without asking.":"Choose the project folders in the sidebar."}</p>
            <button className="row" onClick={()=>setPanel("projects")}><IFolder/>{names || "Select projects"}</button>
            {data?.codingWeb===undefined ? <p>The AI can search the web while it codes. That switch is in Settings on your computer, under Coding.</p> : <>
              <button className="row" disabled={locked || !online} aria-pressed={data.codingWeb} onClick={()=>void setCodingWeb(!data.codingWeb)}><IGlobe/>Search the web {data.codingWeb && <ICheck/>}</button>
              <p>When enabled, the AI can look things up while it codes. Search engines see the words it searches for, which can include some from your project.</p>
            </>}
          </> : agent ? <>
            <label>When it stops<select value={aim?"goal":"once"} onChange={e=>setAim(e.target.value==="goal")}>
              {aimOptions}
            </select></label>
            <p>With a goal it keeps working by itself, and looks again later when it has to wait, until it is done or you stop it. Your computer has to stay on.</p>
            <button className="row" onClick={()=>setPanel("contacts")}><IPeople/>Contacts</button>
            <p>Gmail, web search and emailing contacts without asking are set in Settings on your computer, under Agent.</p>
          </> : <>
            <button className="row" aria-pressed={web} onClick={()=>setWeb(!web)}><IGlobe/>Search the web {web && <ICheck/>}</button>
            <p>When enabled, your computer can send queries to search engines and download pages and pictures from their sites.</p>
          </>}
          <button className="pill bright" onClick={()=>setPanel(undefined)}>Done</button>
        </div>}
      </aside>
    </div>}
    {sure && ticked && <Box title={ticked.size===1?"Delete this chat?":`Delete ${ticked.size} chats?`} close={()=>setSure(false)}>
      <p>{ticked.size===1?"It is":"They are"} deleted from your computer too, and can’t be brought back.{coding?" The project’s files stay as they are.":""}</p>
      <div className="answers"><button className="pill" onClick={()=>setSure(false)}>Cancel</button>
        <button className="pill bright" onClick={()=>void deleteTicked()}>Delete</button></div>
    </Box>}
    {leaving && <Box title="Forget this computer?" close={()=>setLeaving(false)}>
      <p>To connect again, you need a new pairing code from your computer’s screen. If it is only offline, choose Reconnect instead.</p>
      <div className="answers"><button className="pill" onClick={()=>setLeaving(false)}>Cancel</button>
        <button className="pill bright" onClick={forget}>Forget</button></div>
    </Box>}
    <UpdateBox update={update}/>
    {rewrite && <EditQueued key={rewrite.id} message={rewrite} busy={locked} cancel={leaveQueued} save={saveQueued}/>}
    {picking && <PickPage chat={id} folders={draft.folders} link={picking.link} close={()=>setPicking(undefined)} open={p=>{setPicking(undefined);setPageNews({});setPageFull(false);setPage(p);}}/>}
    {page && <PageView page={page} news={pageNews} full={pageFull} setFull={setPageFull} close={()=>{setPageFull(false);setPage(undefined);}}/>}
    {asking && runnable.length>0 && <AskRun commands={asking.commands} projects={runnable} other={ran && going(ran.state)?ran.command:undefined} close={()=>setAsking(undefined)}
      run={project=>{setAsking(undefined);setOutput({chat:id,start:{...asking,chat:id,project,replace:!!ran && going(ran.state)}});}}/>}
    {output && <RunOutput chat={output.chat} start={output.start} windows={!!data?.runs?.windows} close={()=>setOutput(undefined)}/>}
    {photo && <ChatPhoto pic={photo} list={chatPictures([...msgs,live])} open={zoom} close={()=>zoom(undefined)}/>}
    {hint && <button role="status" className="toast" onClick={()=>report("")}>{hint}</button>}
  </main></Reader.Provider>;
}

runCalculators();
createRoot(document.getElementById("root")!).render(<App/>);
