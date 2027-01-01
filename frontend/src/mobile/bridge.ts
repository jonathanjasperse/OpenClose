import type { ChatEvent, Message, ChatFolder, ChatSummary, EngineState, Goal, Project } from "../lib/types";

export interface State {
  queues?: Record<string,{items:{id:string;preview:string;files:number}[];paused?:string}>;
  chats: ChatSummary[] | null;
  groups: ChatFolder[] | null;
  projects: Project[] | null;
  /** context is the length the user fixed, 0 for Auto, and missing when the
   *  computer runs a version that can't change it from here. where is the
   *  server or service a model runs on, if that isn't the computer. */
  models: {id:string; name:string; context?:number; where?:string; own?:boolean}[];
  model: string;
  web: boolean;
  /** Whether the AI may search the web while it codes. Missing when the
   *  computer runs a version that can't change it from here. */
  codingWeb?: boolean;
  thinking: boolean;
  /** What agents were left on with, by chat. Missing when the computer runs a
   *  version without agent mode. */
  goals?: Record<string,Goal>;
  gmail?: boolean; // connected on the computer
  engine: EngineState;
  /** Files can be searched and saved from here. Missing in older versions. */
  editor?: boolean;
  /** Queued messages can be changed. Missing in older versions. */
  queueEdit?: boolean;
  /** A queued message can be sent right away. Missing in older versions. */
  queueNow?: boolean;
  /** What the phone may run on the computer, and ran. Missing in older versions. */
  runs?: {on:boolean; windows:boolean; chats:Record<string,{command:string;state:RunState}>};
  /** Whether pages of projects may be opened here. Missing in older versions. */
  pages?: boolean;
  /** The folder a new project goes in unless the user picks another, "" when
   *  they have to pick. Missing in older versions, which can't make one. */
  newProjectIn?: string;
}
export type RunState = "starting"|"running"|"done"|"stopped";
export interface Live extends Message {
  status?: string;
  approval?: ChatEvent;
  used?: number;
  max?: number;
}
export type Feed = Record<string, Live>;
export type Update = ChatEvent | { type: "sync"; active: Feed } | {type: "ping"} | {type: "refresh"; chatId?: string};
export interface Notice { type: string; data: any; id: number }

let next = 0;
const pending = new Map<number,{resolve:(data:any)=>void; reject:(e:Error)=>void}>();
const queued: Notice[] = [];
let notify: ((m:Notice)=>void) | undefined;

export function subscribe(fn:(m:Notice)=>void) {
  notify = fn;
  queued.splice(0).forEach(fn);
  return () => { notify = undefined; };
}

// One native port, transferred to the bundled main frame at startup.
const ready = new Promise<MessagePort>(resolve => {
  window.addEventListener("message", function receive(e) {
    if (e.data !== "ready" || !e.ports[0]) return;
    window.removeEventListener("message", receive);
    const port = e.ports[0];
    port.onmessage = event => {
      const msg: Notice = JSON.parse(event.data);
      if (!msg.id) {
        if (notify) notify(msg); else queued.push(msg);
        return;
      }
      const task = pending.get(msg.id);
      pending.delete(msg.id);
      if (msg.type === "error") task?.reject(new Error(msg.data));
      else task?.resolve(msg.data);
    };
    resolve(port);
  });
});

export async function call<T = boolean>(op: string, data: object = {}): Promise<T> {
  const port = await ready;
  return new Promise((resolve, reject) => {
    const id = ++next;
    pending.set(id, {resolve, reject});
    port.postMessage(JSON.stringify({id, op, data}));
  });
}

export function apply(feed: Feed, e: Update): Feed {
  if (e.type === "sync") return e.active;
  if (e.type === "refresh" || e.type === "ping" || e.type === "error" || e.type === "title" || e.type === "drive") return feed;
  const previous = feed[e.chatId];
  if (e.type === "done") {
    if (previous?.id !== e.messageId) return feed;
    const next = {...feed};
    delete next[e.chatId];
    return next;
  }
  const m: Live = previous?.id === e.messageId ? {...previous} :
    {id:e.messageId, role:"assistant", content:"", created:new Date().toISOString()};
  switch (e.type) {
    case "content": m.content += e.text ?? ""; m.status=""; break;
    case "thinking": m.thinking = (m.thinking ?? "") + (e.text ?? ""); break;
    case "approval": m.approval=e; break;
    case "resolved": m.approval=undefined; m.status=e.text; break;
    case "usage": m.used=e.used; m.max=e.max; break;
    case "action":
      m.approval=undefined; m.status="";
      if (e.action) m.actions=[...(m.actions ?? []),e.action];
      break;
    case "sources": m.sources=e.sources; break;
    case "progress": case "status": m.status=e.text; break;
  }
  return {...feed,[e.chatId]:m};
}
