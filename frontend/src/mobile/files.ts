// What the parts of Drive share: what the computer sends, the addresses of
// pictures and files, and the small rules that are worth a test.
import { call, type Notice } from "./bridge";

export interface Item { name:string; path:string; dir?:boolean; kind:string; size:number; modified:number; star?:boolean }
export interface Status { folder:string; free:number; total:number; missing:boolean }
export interface Trashed { id:string; path:string; when:number; item:Item }
export interface Version { id:string; when:number; size:number }
export interface Details extends Item { created?:number; bytes:number; files:number; folders:number; location:string; versions:Version[]|null }
export interface Usage { folder:string; free:number; total:number; used:number; files:number; kinds:Record<string,number>; trash:number; earlier:number; largest:Item[]|null }
export interface Transfer { id:string; up:boolean; name:string; path:string; done:number; total:number; state:"waiting"|"running"|"done"|"failed"|"stopped"; problem:string }
export interface Run { text:string; font?:number; b?:boolean; i?:boolean; u?:boolean; s?:boolean; link?:string }
export interface Block { id:number; kind:string; level?:number; list?:string; align?:string; runs?:Run[]; rows?:Block[][][]; fixed?:boolean; pictures?:string[]; same?:boolean; like?:number; cells?:Block[] }
export interface Part { names:string[]; from:number; grid:{name:string; rows:string[][]|null; formulas:string[][]|null; numRows:number; numCols:number} }
export interface Page { item:Item; shape:"text"|"word"|"sheet"|"none"; rev:string; readOnly?:boolean; why?:string; convert?:boolean; text?:string; blocks?:Block[]; sheet?:Part }
export interface Saved { changed?:boolean; item:Item; rev:string }

/** Asks the computer. Older versions of the app there don't have Drive. */
export async function ask<T=boolean>(route:string, data:object={}): Promise<T> {
  try { return await call<T>("drive/"+route,data); }
  catch(e) {
    if(/^404 page not found/.test((e as Error).message)) throw new Error("Update OpenClose on your computer to use Drive.");
    throw e;
  }
}

// The bridge has one listener, the app itself, which passes on what is Drive's.
const listeners=new Set<(n:Omit<Notice,"id">)=>void>();
export const driveNotice=(type:string,data:unknown)=>listeners.forEach(fn=>fn({type,data}));
export function onDrive(fn:(n:Omit<Notice,"id">)=>void) { listeners.add(fn); return ()=>{listeners.delete(fn);}; }

export const parent=(p:string)=>p.includes("/") ? p.slice(0,p.lastIndexOf("/")) : "";
export const leaf=(p:string)=>p.slice(p.lastIndexOf("/")+1);
/** The name without its ending, which a rename leaves alone. */
export function stem(i:{name:string;dir?:boolean}) {
  const dot=i.name.lastIndexOf(".");
  return i.dir || dot<1 ? i.name : i.name.slice(0,dot);
}
/** The folders on the way to a path, with the path of each. */
export const crumbs=(p:string)=>p ? p.split("/").map((name,i,all)=>({name,path:all.slice(0,i+1).join("/")})) : [];
export const inside=(p:string, folder:string)=>p===folder || p.startsWith(folder+"/");

const at=(i:Item)=>`path=${encodeURIComponent(i.path)}&v=${i.modified}`;
export const smallURL=(i:Item)=>`/drive/small?${at(i)}&kind=${i.kind}`;
export const fileURL=(i:Item)=>`/drive/file?${at(i)}`;
/** The picture itself, turned into a JPEG first where the page can't show it. */
export const pictureURL=(i:Item)=>/\.(heic|heif)$/i.test(i.name) ? `/drive/view?${at(i)}&size=${i.size}` : fileURL(i);
export const partURL=(path:string, part:string)=>`/drive/part?path=${encodeURIComponent(path)}&part=${encodeURIComponent(part)}`;

export type Order={by:"name"|"modified"|"size"; down:boolean};
const names=new Intl.Collator(undefined,{numeric:true,sensitivity:"base"});
/** Folders first, and names the way people count: 2 before 10. */
export function sorted(items:Item[], order:Order) {
  const way=order.down ? -1 : 1;
  return [...items].sort((a,b)=>Number(!!b.dir)-Number(!!a.dir)
    || (order.by==="name" || order.by==="size" && a.dir ? 0 : way*(a[order.by as "size"]-b[order.by as "size"]))
    || (order.by==="name" ? way : 1)*names.compare(a.name,b.name));
}

export function room(bytes:number) {
  if(bytes>=9.995e11) return (bytes/1e12).toFixed(bytes>=1e13?0:1)+" TB";
  if(bytes>=1e9) return (bytes/1e9).toFixed(bytes>=1e11?0:1)+" GB";
  if(bytes>=1e6) return (bytes/1e6).toFixed(bytes>=1e8?0:1)+" MB";
  return bytes>=1000 ? Math.round(bytes/1000)+" KB" : bytes+(bytes===1?" byte":" bytes");
}
export const day=(ms:number)=>{
  const d=new Date(ms), now=new Date();
  if(d.toDateString()===now.toDateString()) return d.toLocaleTimeString([],{hour:"numeric",minute:"2-digit"});
  return d.toLocaleDateString([],{month:"short",day:"numeric",year:d.getFullYear()===now.getFullYear()?undefined:"numeric"});
};
export const kindNames:Record<string,string>={image:"Pictures",video:"Videos",audio:"Sound",pdf:"PDFs",document:"Documents",sheet:"Spreadsheets",slides:"Presentations",
  text:"Text",code:"Code",archive:"Archives",app:"Apps",other:"Other files"};

/** What the transfers come to, for the line above the modes. */
export function progress(list:Transfer[]) {
  const left=list.filter(t=>t.state==="waiting" || t.state==="running"), failed=list.filter(t=>t.state==="failed").length;
  const known=left.filter(t=>t.total>0), total=known.reduce((n,t)=>n+t.total,0);
  const files=(n:number)=>n===1?"1 file":n+" files";
  const share=total ? Math.floor(100*known.reduce((n,t)=>n+t.done,0)/total) : 0;
  const text=left.length ? `${left.every(t=>t.up)?"Uploading":left.some(t=>t.up)?"Moving":"Downloading"} ${files(left.length)}${total?` · ${share}%`:""}`
    : failed ? `${files(failed)} didn’t arrive` : list.some(t=>t.state==="done") ? `${files(list.filter(t=>t.state==="done").length)} done` : "";
  return {text,share,busy:left.length>0,failed};
}

// ---------------------------------------------------------------- Word documents

const same=(a:Run,b:Run)=>(a.font||0)===(b.font||0) && !a.b===!b.b && !a.i===!b.i && !a.u===!b.u && !a.s===!b.s && (a.link||"")===(b.link||"");
/** Joins neighbours in the same look, so that equal text compares as equal. */
export function joined(runs:Run[]=[]): Run[] {
  const out:Run[]=[];
  for(const r of runs) {
    if(!r.text) continue;
    const last=out[out.length-1];
    if(last && same(last,r)) last.text+=r.text; else out.push({...r});
  }
  return out;
}
export function equal(a:Run[]=[], b:Run[]=[]) {
  const x=joined(a), y=joined(b);
  return x.length===y.length && x.every((r,i)=>r.text===y[i].text && same(r,y[i]));
}
export const plain=(b:Block):string=>(b.runs??[]).map(r=>r.text).join("");
/** All of a document as paragraphs, for a copy that starts from nothing. */
export function loose(blocks:Block[]): Block[] {
  return blocks.flatMap(b=>b.rows ? b.rows.map(row=>({id:0,kind:"p",runs:[{text:row.map(cell=>cell.map(plain).join(" ")).join("\t")}]}))
    : [{id:0,kind:b.kind,level:b.level,runs:(b.runs??[]).map(({text,b,i,u,s})=>({text,b,i,u,s}))}]);
}
/** The number in front of each paragraph of a numbered list, or 0. A list goes
 *  on after other text when the file says that it is the same one. */
export function numbers(blocks:{kind:string;level:number;list:string}[]) {
  const counts=new Map<string,number>();
  let last="";
  return blocks.map(b=>{
    if(b.kind!=="ol") { if(b.kind!=="li") last=""; return 0; }
    const list=b.list || last || "new";
    if(!b.list && !last) counts.clear();
    last=list;
    for(const k of counts.keys()) { const [l,level]=k.split("\n"); if(l===list && Number(level)>b.level) counts.delete(k); }
    const key=list+"\n"+b.level, n=(counts.get(key)??0)+1;
    counts.set(key,n);
    return n;
  });
}

// ---------------------------------------------------------------- spreadsheets

/** The letters of a column, counted from 0: A, Z, AA. */
export function column(n:number): string { return (n>25 ? column(Math.floor(n/26)-1) : "")+String.fromCharCode(65+n%26); }
export const cellName=(row:number, col:number)=>column(col)+(row+1);
