// What the phone sends to the computer's mouse and keyboard.
export type Mod = "Control"|"Alt"|"Shift"|"Meta";
/** A place on a display, from 0 to 1 across and down. */
export interface At { on:number; x:number; y:number }
export type Act =
  | At & {do:"click"; right?:boolean; mods?:Mod[]}
  | At & {do:"down"|"move"|"up"}
  | At & {do:"scroll"; dx:number; dy:number}
  | {do:"type"; text:string}
  | {do:"key"; key:string; mods?:Mod[]};

/** Keys sent by name. Everything else is sent as the text it makes. */
export const named=new Set(["Enter","Backspace","Tab","Escape","Delete","Insert","Home","End","PageUp","PageDown",
  "ArrowLeft","ArrowUp","ArrowRight","ArrowDown","F1","F2","F3","F4","F5","F6","F7","F8","F9","F10","F11","F12"]);

/** Sends acts one request at a time so they stay in order, joining those
 *  that pile up meanwhile. After a long wait the rest are dropped: a click
 *  meant for what was on the screen then could land on something else now. */
export function sender(send:(acts:Act[])=>Promise<unknown>, failed:(why:string)=>void, clock=Date.now) {
  let queue: Act[]=[], busy=false;
  async function run() {
    busy=true;
    while(queue.length) {
      const began=clock();
      try {
        await send(queue.splice(0,32));
        if(clock()-began>4000 && queue.length) {
          queue=[];failed("The connection to your computer is slow, so your last touches weren't sent.");
        }
      } catch(e) { queue=[];failed((e as Error).message); }
    }
    busy=false;
  }
  return (...acts:Act[])=>{
    for(const a of acts) {
      const last=queue[queue.length-1];
      if(a.do==="move" && last?.do==="move")queue[queue.length-1]=a;
      else if(a.do==="scroll" && last?.do==="scroll" && a.on===last.on)
        queue[queue.length-1]={...last,dx:limit(last.dx+a.dx),dy:limit(last.dy+a.dy)};
      else if(a.do==="type" && last?.do==="type" && last.text.length+a.text.length<900)
        queue[queue.length-1]={do:"type",text:last.text+a.text};
      else queue.push(a);
    }
    if(!busy)void run();
  };
}
const limit=(n:number)=>Math.max(-100,Math.min(100,n));

/** The keys that turn what was in the typing field into what is there now.
 *  Phone keyboards change words after the fact, so this compares the text
 *  instead of listening for keys. Held modifiers go with the first letter. */
export function typed(was:string, now:string, mods:Mod[]=[]): Act[] {
  let same=0;
  while(same<was.length && same<now.length && was[same]===now[same])same++;
  if(same && /[\ud800-\udbff]/.test(was[same-1]))same--; // never half an emoji
  const out: Act[]=[...was.slice(same)].map(()=>({do:"key",key:"Backspace"}));
  let text=now.slice(same);
  if(mods.length && text) {
    const [first]=text;
    out.push({do:"key",key:first==="\n"?"Enter":first,mods});
    text=text.slice(first.length);
  }
  for(let i=0;i<text.length;) {
    let end=Math.min(text.length,i+800);
    if(end<text.length && /[\ud800-\udbff]/.test(text[end-1]))end--;
    out.push({do:"type",text:text.slice(i,end)});i=end;
  }
  return out;
}
