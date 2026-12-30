// A Word document as the page shows and edits it. The browser does the typing,
// so the paragraphs are plain elements that React leaves alone. Each remembers
// which paragraph of the file it is, and a save says which ones changed.
import { useEffect, useLayoutEffect, useRef, useState, type MutableRefObject } from "react";
import { IBullets, IRedo, IUndo } from "../components/Icons";
import { equal, joined, loose, numbers, partURL, type Block, type Page, type Run } from "./files";
import type { Take } from "./Doc";

const tags=[["b","b"],["i","i"],["u","u"],["s","s"]] as const;
function write(p:HTMLElement, b:Block) {
  for(const r of b.runs ?? []) {
    let host:HTMLElement=document.createElement("span");
    if(r.font)host.dataset.font=String(r.font);
    if(r.link)host.dataset.link=r.link;
    p.append(host);
    for(const [key,tag] of tags) if(r[key]) {const e=document.createElement(tag);host.append(e);host=e;}
    r.text.split("\n").forEach((line,i)=>{if(i)host.append(document.createElement("br"));if(line)host.append(line);});
  }
  // An element shows neither nothing nor a last line break by itself.
  const text=(b.runs ?? []).map(r=>r.text).join("");
  if(!text || text.endsWith("\n"))p.append(document.createElement("br"));
}
function paragraph(b:Block, path:string) {
  const p=document.createElement("p");
  p.dataset.id=String(b.id);p.dataset.kind=b.kind;
  if(b.level)p.dataset.level=String(b.level);
  if(b.list)p.dataset.list=b.list;
  if(b.align)p.dataset.align=b.align;
  if(b.runs?.length || !b.pictures?.length)write(p,b);
  if(b.fixed) {
    p.dataset.fixed="1";p.contentEditable="false";
    for(const part of b.pictures ?? []) {
      const img=document.createElement("img");
      img.loading="lazy";img.alt="Picture";img.src=partURL(path,part);p.append(img);
    }
  }
  return p;
}
function build(blocks:Block[], path:string) {
  const all=document.createDocumentFragment();
  for(const b of blocks) {
    if(!b.rows){all.append(paragraph(b,path));continue;}
    const box=document.createElement("div"), table=document.createElement("table"), body=document.createElement("tbody");
    box.dataset.id=String(b.id);box.dataset.kind="table";box.contentEditable="false";
    for(const row of b.rows) {
      const tr=document.createElement("tr");
      for(const cell of row) {
        const td=document.createElement("td");
        td.append(...cell.map(c=>paragraph(c,path)));
        tr.append(td);
      }
      body.append(tr);
    }
    table.append(body);box.append(table);all.append(box);
  }
  return all;
}

/** Reads the words of an element back, with the look of each piece. */
function read(el:Node): Run[] {
  const out:Run[]=[];
  const look=(n:Node):Run=>{
    const r:Run={text:""}, seen={b:false,i:false};
    for(let e=n.parentElement;e && e!==el.parentElement;e=e.parentElement) {
      const {fontWeight:w,fontStyle:i,textDecorationLine:d}=e.style;
      if(!seen.b && (w || e.tagName==="B" || e.tagName==="STRONG")){seen.b=true;r.b=w ? w==="bold" || Number(w)>=600 : true;}
      if(!seen.i && (i || e.tagName==="I" || e.tagName==="EM")){seen.i=true;r.i=i ? i==="italic" : true;}
      if(e.tagName==="U" || d.includes("underline"))r.u=true;
      if(/^(S|STRIKE|DEL)$/.test(e.tagName) || d.includes("line-through"))r.s=true;
      if(!r.font && e.dataset.font)r.font=Number(e.dataset.font);
      if(!r.link && e.dataset.link)r.link=e.dataset.link;
    }
    return r;
  };
  (function walk(n:Node) {
    if(n.nodeType===3)out.push({...look(n),text:(n as Text).data});
    else if(n.nodeName==="BR")out.push({...look(n),text:"\n"});
    else n.childNodes.forEach(walk);
  })(el);
  const last=out[out.length-1]; // the line break that only holds the line open
  if(last?.text.endsWith("\n"))last.text=last.text.slice(0,-1);
  return joined(out);
}

function collect(host:HTMLElement, blocks:Block[]): Block[] {
  const before=new Map(blocks.map(b=>[b.id,b])), seen=new Set<number>();
  let last=0;
  const out:Block[]=[];
  for(const node of host.childNodes) {
    const el=node as HTMLElement, data=el.dataset ?? {} as DOMStringMap;
    if(node.nodeType===3 && !(node as Text).data.trim())continue;
    const id=Number(data.id ?? 0), old=before.get(id);
    if(old && !seen.has(id) && (old.fixed || old.rows)) {
      seen.add(id);
      const cells=old.fixed ? [] : (old.rows ?? []).flat(2).filter(c=>!c.fixed).flatMap(c=>{
        const p=el.querySelector(`p[data-id="${c.id}"]`), runs=p ? read(p) : [];
        return equal(runs,c.runs) ? [] : [{id:c.id,kind:c.kind,runs}];
      });
      out.push(cells.length ? {id,kind:"table",cells} : {id,kind:old.kind,same:true});
      continue;
    }
    if(data.fixed || data.kind==="table")continue; // a second copy of what only the file can hold
    const kind=data.kind ?? "p", level=Number(data.level ?? 0), runs=read(node);
    const same=!!old && !seen.has(id) && old.kind===kind && (old.level ?? 0)===level && equal(runs,old.runs);
    out.push(same ? {id,kind,same} : {id,kind,level,runs,...(id?{}:{like:last})});
    if(id){seen.add(id);last=id;}
  }
  return out;
}

function count(host:HTMLElement) {
  const list=[...host.children] as HTMLElement[];
  const n=numbers(list.map(e=>({kind:e.dataset.kind ?? "p",level:Number(e.dataset.level ?? 0),list:e.dataset.list ?? ""})));
  list.forEach((e,i)=>{const text=n[i]?n[i]+".":"";if((e.dataset.number ?? "")!==text){if(text)e.dataset.number=text;else delete e.dataset.number;}});
}

const kinds=[["p","Text"],["title","Title"],["h1","Heading 1"],["h2","Heading 2"],["h3","Heading 3"]];
export function Word({page,editing,take,touched}:{page:Page;editing:boolean;take:MutableRefObject<Take>;touched:()=>void}) {
  const host=useRef<HTMLDivElement>(null);
  const blocks=page.blocks ?? [];
  const [look,setLook]=useState({kind:"p",b:false,i:false,u:false,s:false});
  useLayoutEffect(()=>{host.current!.replaceChildren(build(blocks,page.item.path));count(host.current!);},[page]);
  // In a table each cell takes typing by itself, so its frame can't be deleted.
  useLayoutEffect(()=>{host.current!.querySelectorAll("td").forEach(td=>{td.contentEditable=String(editing);});if(!editing)host.current!.blur();},[editing,page]);
  take.current=copy=>{
    const now=collect(host.current!,blocks);
    if(!copy)return [{blocks:now}];
    const old=new Map(blocks.map(b=>[b.id,b]));
    return [{blocks:loose(now.map(b=>{
      const was=old.get(b.id);
      if(b.same && was)return was;
      if(!b.cells || !was?.rows)return b;
      return {...was,rows:was.rows.map(r=>r.map(c=>c.map(p=>b.cells!.find(x=>x.id===p.id) ?? p)))};
    }))}];
  };

  /** The paragraphs that the selection touches, outside tables. */
  function chosen(): HTMLElement[] {
    const s=getSelection();
    if(!s?.rangeCount || !host.current!.contains(s.anchorNode))return [];
    const range=s.getRangeAt(0);
    return ([...host.current!.children] as HTMLElement[]).filter(e=>range.intersectsNode(e) && !e.dataset.fixed && e.dataset.kind!=="table");
  }
  function change(fn:(e:HTMLElement)=>void) {
    const list=chosen();
    if(!list.length)return;
    list.forEach(fn);count(host.current!);touched();see();
  }
  const see=()=>{
    const on=(c:string)=>document.queryCommandState(c);
    if(host.current!.contains(getSelection()?.anchorNode ?? null))
      setLook({kind:chosen()[0]?.dataset.kind ?? "",b:on("bold"),i:on("italic"),u:on("underline"),s:on("strikeThrough")});
  };
  useEffect(()=>{
    if(!editing)return;
    document.execCommand("styleWithCSS",false,"false");
    document.execCommand("defaultParagraphSeparator",false,"p");
    document.addEventListener("selectionchange",see);
    // Typing goes on where the file ends, or in its first line when it is empty.
    host.current!.focus({preventScroll:true});
    return ()=>document.removeEventListener("selectionchange",see);
  },[editing]);

  function before(e:InputEvent) {
    const s=getSelection(), at=s?.anchorNode, el=at && (at.nodeType===1 ? at as Element : at.parentElement);
    if(e.inputType==="insertParagraph") {
      if(el?.closest("td")){e.preventDefault();document.execCommand("insertLineBreak");return;}
      const p=chosen()[0];
      // Enter in an empty line of a list ends the list.
      if(p && s!.isCollapsed && /^(li|ol)$/.test(p.dataset.kind!) && !p.textContent){e.preventDefault();plainText(p);count(host.current!);touched();}
    }
    if(e.inputType==="deleteContentBackward" && s?.isCollapsed && !el?.closest("td")) {
      const p=chosen()[0];
      if(!p || !/^(li|ol)$/.test(p.dataset.kind!))return;
      const start=document.createRange();start.selectNodeContents(p);start.setEnd(s.anchorNode!,s.anchorOffset);
      if(!start.toString()){e.preventDefault();plainText(p);count(host.current!);touched();}
    }
    if(e.inputType.startsWith("format") && !/^format(Bold|Italic|Underline|StrikeThrough)$/.test(e.inputType))e.preventDefault();
  }
  const plainText=(p:HTMLElement)=>{p.dataset.kind="p";delete p.dataset.level;delete p.dataset.list;};
  useEffect(()=>{const el=host.current!;const fn=(e:Event)=>before(e as InputEvent);el.addEventListener("beforeinput",fn);return ()=>el.removeEventListener("beforeinput",fn);},[]);

  function typed(e:React.FormEvent) {
    const kind=(e.nativeEvent as InputEvent).inputType;
    if(kind==="insertParagraph") {
      // The line after a heading is text again.
      const p=chosen()[0];
      if(p && !p.textContent && /^(title|h\d)$/.test(p.dataset.kind ?? ""))p.dataset.kind="p";
    }
    count(host.current!);touched();
  }
  const list=(kind:string)=>change(e=>{
    if(e.dataset.kind===kind)plainText(e);
    else {e.dataset.kind=kind;delete e.dataset.list;}
  });
  const step=(by:number)=>change(e=>{
    if(!/^(li|ol)$/.test(e.dataset.kind!))return;
    const level=Math.max(0,Math.min(8,Number(e.dataset.level ?? 0)+by));
    if(level)e.dataset.level=String(level);else delete e.dataset.level;
  });
  const press=(label:string,on:boolean|undefined,fn:()=>void,face:React.ReactNode)=><button key={label} aria-label={label} aria-pressed={on}
    onPointerDown={e=>e.preventDefault()} onMouseDown={e=>e.preventDefault()} onClick={fn}>{face}</button>;
  const command=(name:string)=>()=>{document.execCommand(name);see();};
  return <>
    <div className="reading"><div ref={host} className="word" contentEditable={editing} suppressContentEditableWarning spellCheck={editing}
      onInput={typed} onPaste={e=>{e.preventDefault();document.execCommand("insertText",false,e.clipboardData.getData("text/plain"));}} onDrop={e=>e.preventDefault()}/></div>
    {editing && <div className="desk-keys format">
      {press("Undo",undefined,()=>{document.execCommand("undo");count(host.current!);},<IUndo size={19}/>)}
      {press("Redo",undefined,()=>{document.execCommand("redo");count(host.current!);},<IRedo size={19}/>)}
      {press("Bold",look.b,command("bold"),<b>B</b>)}{press("Italic",look.i,command("italic"),<em>I</em>)}
      {press("Underline",look.u,command("underline"),<u>U</u>)}{press("Strikethrough",look.s,command("strikeThrough"),<s>S</s>)}
      {press("Bulleted list",look.kind==="li",()=>list("li"),<IBullets size={20}/>)}{press("Numbered list",look.kind==="ol",()=>list("ol"),"1.")}
      {/^(li|ol)$/.test(look.kind) && <>{press("Less indent",undefined,()=>step(-1),"⇤")}{press("More indent",undefined,()=>step(1),"⇥")}</>}
      {kinds.map(([k,name])=>press(name,look.kind===k,()=>change(e=>{plainText(e);e.dataset.kind=k;}),name))}
    </div>}
  </>;
}
