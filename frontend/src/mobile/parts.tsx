// Small pieces that Drive's screens share.
import { useEffect, useRef, useState, type ReactNode } from "react";
import { IArchive, IChevron, IChip, ICode, IDoc, IFolder, IImage, IMusic, ISheet, ISlides, IText, IVideo } from "../components/Icons";
import { call } from "./bridge";
import { onDrive, room, smallURL, type Item } from "./files";

const icons:Record<string,(p:{size?:number})=>ReactNode>={folder:IFolder,image:IImage,video:IVideo,audio:IMusic,document:IDoc,pdf:IDoc,sheet:ISheet,slides:ISlides,
  text:IText,code:ICode,archive:IArchive,app:IChip};
export function KindIcon({item,size=22}:{item:{kind:string};size?:number}) {
  const Icon=icons[item.kind] ?? IDoc;
  return <Icon size={size}/>;
}

export const Left=()=><IChevron size={24} style={{transform:"rotate(90deg)"}}/>;
export const Right=()=><IChevron size={24} style={{transform:"rotate(-90deg)"}}/>;

/** A small picture of a file, or the sign of its kind. */
export function Small({item,big=false}:{item:Item;big?:boolean}) {
  const [failed,setFailed]=useState(false);
  const src=smallURL(item);
  useEffect(()=>setFailed(false),[src]);
  const picture=(item.kind==="image" || item.kind==="video") && !failed;
  return <span className={"small"+(big?" big":"")}>
    {picture ? <img src={src} alt="" loading="lazy" draggable={false} onError={()=>setFailed(true)}/> : <KindIcon item={item} size={big?38:22}/>}
    {item.kind==="pdf" && <em>PDF</em>}
    {picture && item.kind==="video" && <em>▶</em>}
  </span>;
}

/** Asks something over the rest of the screen. */
export function Box({title,children,close}:{title:string;children?:ReactNode;close:()=>void}) {
  return <div className="shade box" onClick={close}>
    <div role="dialog" aria-label={title} onClick={e=>e.stopPropagation()}><h2>{title}</h2>{children}</div>
  </div>;
}

export function NameBox({title,value="",action,children,close,done}:{title:string;value?:string;action:string;children?:ReactNode;close:()=>void;done:(name:string)=>void}) {
  const [name,setName]=useState(value);
  const field=useRef<HTMLInputElement>(null);
  useEffect(()=>{field.current?.focus();field.current?.select();},[]);
  return <Box title={title} close={close}>
    <form onSubmit={e=>{e.preventDefault();if(name.trim())done(name.trim());}}>
      <input ref={field} aria-label="Name" value={name} autoComplete="off" onChange={e=>setName(e.target.value)}/>
      {children}
      <div className="answers"><button type="button" className="pill" onClick={close}>Cancel</button>
        <button className="pill bright" disabled={!name.trim()}>{action}</button></div>
    </form>
  </Box>;
}

/** Shown while a file is on its way to the phone. */
export function Coming({item}:{item:Item}) {
  const [done,setDone]=useState(0);
  useEffect(()=>onDrive(({type,data})=>{if(type==="fetch" && data.path===item.path)setDone(data.done);}),[item.path]);
  return <div className="nothing"><p>Opening…</p>
    {done>0 && <><progress max={item.size||1} value={done}/><small>{room(done)} of {room(item.size)}</small></>}</div>;
}

/** For a file the phone has no viewer for, or one that couldn't be shown. */
export function Nothing({item,why,say}:{item:Item;why?:string;say:(s:string)=>void}) {
  const [busy,setBusy]=useState(false);
  return <div className="nothing"><KindIcon item={item} size={54}/><b>{item.name}</b><small>{room(item.size)}</small>
    <p>{why || "OpenClose can’t show this kind of file. Another app on your phone may be able to open it."}</p>
    <button className="pill bright" disabled={busy} onClick={()=>{
      setBusy(true);
      call("driveOpen",{items:[item]}).catch(e=>say(e.message)).finally(()=>setBusy(false));
    }}>{busy?"Getting the file…":"Open with another app"}</button>
    <button className="pill" onClick={()=>{call("driveDownload",{items:[item]}).then(()=>say("Saving to your phone’s Downloads"),e=>say(e.message));}}>Save to phone</button>
  </div>;
}
