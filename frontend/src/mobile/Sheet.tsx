// A spreadsheet, cell by cell. Only the rows in sight are in the page, and they
// are fetched as they come near.
import { useEffect, useLayoutEffect, useRef, useState, type MutableRefObject } from "react";
import { ICheck } from "../components/Icons";
import { ask, cellName, column, type Page, type Part } from "./files";
import type { Take } from "./Doc";

const tall=36, chunk=200, wide=112, spare=40;
interface Rows { rows:Map<number,string[]>; formulas:Map<number,string[]>; high:number; across:number }
function add(to:Rows|undefined, p:Part): Rows {
  const out:Rows={rows:new Map(to?.rows),formulas:new Map(to?.formulas),high:p.grid.numRows,across:p.grid.numCols};
  (p.grid.rows ?? []).forEach((r,i)=>out.rows.set(p.from+i,r));
  (p.grid.formulas ?? []).forEach((r,i)=>out.formulas.set(p.from+i,r));
  return out;
}

export function Sheet({page,locked,take,touched,say}:{page:Page;locked:boolean;take:MutableRefObject<Take>;touched:(on:boolean)=>void;say:(s:string)=>void}) {
  const first=page.sheet!;
  const [name,setName]=useState(first.grid.name);
  const [sheets,setSheets]=useState<Record<string,Rows>>({[first.grid.name]:add(undefined,first)});
  const [edits,setEdits]=useState<Record<string,Record<string,string>>>({});
  const [at,setAt]=useState<{row:number;col:number}>();
  const [text,setText]=useState("");
  const [top,setTop]=useState(0);
  const [high,setHigh]=useState(600);
  const box=useRef<HTMLDivElement>(null);
  const field=useRef<HTMLInputElement>(null);
  const asked=useRef(new Set([first.grid.name+"\n0"]));
  const sheet=sheets[name];
  const canEdit=!page.readOnly;
  take.current=()=>Object.entries(edits).filter(([,c])=>Object.keys(c).length).map(([sheet,cells])=>({sheet,cells:Object.entries(cells).map(([cell,text])=>({cell,text}))}));

  async function fetchRows(sheet:string, from:number) {
    const key=sheet+"\n"+from;
    if(asked.current.has(key))return;
    asked.current.add(key);
    try {
      const p=await ask<Page>("page",{path:page.item.path,sheet,from});
      if(p.rev!==page.rev && from>0){say("This file changed on your computer. Close it and open it again.");return;}
      if(p.sheet)setSheets(s=>({...s,[sheet]:add(s[sheet],p.sheet!)}));
    } catch(e) { asked.current.delete(key);say((e as Error).message); }
  }
  useLayoutEffect(()=>{
    const o=new ResizeObserver(()=>setHigh(box.current?.clientHeight ?? 600));
    o.observe(box.current!);return ()=>o.disconnect();
  },[]);
  const start=Math.max(0,Math.floor(top/tall)-8), rows=(sheet?.high ?? 0)+(canEdit?spare:0), end=Math.min(rows,Math.ceil((top+high)/tall)+8);
  useEffect(()=>{
    if(!sheet){void fetchRows(name,0);return;}
    for(let r=Math.floor(start/chunk)*chunk;r<Math.min(end,sheet.high);r+=chunk)void fetchRows(name,r);
  },[name,start,end,!!sheet]);
  const across=Math.min(60,Math.max(canEdit?8:1,(sheet?.across ?? 0)+(canEdit?3:0)));

  const value=(row:number,col:number)=>edits[name]?.[cellName(row,col)] ?? sheet?.rows.get(row)?.[col] ?? "";
  const source=(row:number,col:number)=>edits[name]?.[cellName(row,col)] ?? (sheet?.formulas.get(row)?.[col] || sheet?.rows.get(row)?.[col] || "");
  function put() {
    if(!at || locked)return;
    const cell=cellName(at.row,at.col);
    const original=sheet?.formulas.get(at.row)?.[at.col] || sheet?.rows.get(at.row)?.[at.col] || "";
    const next={...edits,[name]:{...edits[name]}};
    if(text===original)delete next[name][cell];else next[name][cell]=text;
    setEdits(next);touched(Object.values(next).some(c=>Object.keys(c).length));
  }
  function select(row:number,col:number) {
    put();setAt({row,col});setText(source(row,col));
  }
  return <>
    <div className="cells" ref={box} onScroll={e=>setTop(e.currentTarget.scrollTop)}>
      {!sheet ? <p className="muted">Opening…</p> : <table style={{width:52+across*wide}}>
        <thead><tr><th/>{Array.from({length:across},(_,c)=><th key={c} data-on={at?.col===c || undefined}>{column(c)}</th>)}</tr></thead>
        <tbody>
          {start>0 && <tr style={{height:start*tall}}/>}
          {Array.from({length:Math.max(0,end-start)},(_,i)=>{const r=start+i;return <tr key={r}><th data-on={at?.row===r || undefined}>{r+1}</th>
            {Array.from({length:across},(_,c)=>{
              const shown=value(r,c), here=at?.row===r && at.col===c;
              return <td key={c} className={(here?"here ":"")+(edits[name]?.[cellName(r,c)]!==undefined?"edited ":"")+(/^-?[\d.,\s%$€£]+$/.test(shown)?"number":"")} onClick={()=>select(r,c)}>{shown}</td>;
            })}</tr>;})}
          {end<rows && <tr style={{height:(rows-end)*tall}}/>}
        </tbody></table>}
    </div>
    {(sheet?.across ?? 0)>60 && <small className="count">Showing the first 60 columns</small>}
    {at && <form className="cell-bar" onSubmit={e=>{e.preventDefault();select(at.row+1,at.col);}}>
      <b>{cellName(at.row,at.col)}</b>
      <input ref={field} aria-label={"Cell "+cellName(at.row,at.col)} value={text} readOnly={!canEdit || locked} autoComplete="off" autoCapitalize="none"
        placeholder={canEdit?"Text, a number or =SUM(A1:A5)":"Empty"} enterKeyHint="next" onChange={e=>{setText(e.target.value);touched(true);}} onBlur={put}/>
      {canEdit && <button aria-label="Enter" disabled={locked} onPointerDown={e=>e.preventDefault()}><ICheck size={20}/></button>}
    </form>}
    {first.names.length>1 && <div className="desk-keys">{first.names.map(n=><button key={n} aria-pressed={n===name}
      onClick={()=>{put();setName(n);setAt(undefined);box.current?.scrollTo(0,0);}}>{n}</button>)}</div>}
  </>;
}
