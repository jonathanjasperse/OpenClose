// What the phone's code editor knows of an open file, apart from its screen.
import type { FileView } from "../lib/types";

export interface Tab {
  path: string;
  view?: FileView; // not there while the file loads
  error?: string;
  text: string;    // as typed
  saved: string;   // as it is on the computer, when opened or last saved
  version: string; // of the file on the computer that `saved` matches
  /** It changed or went away on the computer while it had unsaved changes. */
  outside?: "changed" | "gone";
}

export const unsaved=(t:Tab)=>t.view?.kind==="text" && t.text!==t.saved;

export const opened=(path:string,view?:FileView):Tab=>({path,view,text:view?.text ?? "",saved:view?.text ?? "",version:view?.version ?? ""});

/** What a file's version on the computer now means for a tab. A file without
 *  unsaved changes is simply loaded again, unless it is gone. */
export function conflict(t:Tab,now:string):Tab {
  const outside=now===t.version ? undefined : !now ? "gone" as const : unsaved(t) ? "changed" as const : undefined;
  return outside===t.outside ? t : {...t,outside};
}

/** The start of a message to the AI about a place in a file. */
export function reference(path:string,line:number,selected:string):string {
  const code=selected.trim() ? selected.slice(0,4000).replace(/\s+$/,"") : "";
  return "In `"+path+"`, line "+line+":\n"+(code ? "```\n"+code+"\n```\n" : "");
}
