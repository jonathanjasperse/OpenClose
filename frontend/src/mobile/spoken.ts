import { Lexer, type Token, type Tokens } from "marked";
import type { Message } from "../lib/types";

const reference = (thing:string) => `You can see the ${thing} in our conversation history.`;
const sheets = new Set(["sheet","xlsx","excel","spreadsheet","workbook"]);
const url = /^(?:https?:\/\/|www\.|mailto:)/i;

function sentence(text:string) {
  const words=text.trim();
  return !words ? "" : words+(/[.!?:;]$/.test(words)?" ":". ");
}

// Use Markdown structure rather than reading the rendered controls, hidden
// reasoning, diff text, or raw URLs. Preserve ordinary link labels.
function read(tokens:Token[]=[]):string {
  return tokens.map((t):string=>{
    switch (t.type) {
      case "code": {
        const lang=(t.lang??"").trim().toLowerCase().split(/\s+/)[0];
        const what=sheets.has(lang)?"spreadsheet":lang==="chart"?"chart":["calculator","calc"].includes(lang)?"calculator":
          ["diagram","mermaid"].includes(lang)?"diagram":"code";
        return reference(what)+" ";
      }
      case "codespan":
        return /^[\w .-]{1,28}$/.test(t.text) ? t.text : " "+reference("code")+" ";
      case "table": return reference("table")+" ";
      case "image": return " "+reference("image")+" ";
      case "link": return url.test(t.text) || t.text===t.href ? " "+reference("link")+" " : read(t.tokens);
      case "html": return t.block ? reference("markup")+" " : "";
      case "heading": case "paragraph": case "blockquote": return sentence(read(t.tokens));
      case "list": return t.items.map((item:Tokens.ListItem)=>sentence(read(item.tokens))).join("");
      case "br": case "hr": case "space": return " ";
      case "del": case "def": return "";
      default: return "tokens" in t && t.tokens ? read(t.tokens) : "text" in t ? t.text : "";
    }
  }).join("");
}

/** Whether a reply that just ended is one to read out by itself: not one that
 *  was stopped or failed. */
export function readsItself(m?:Pick<Message,"role"|"content"|"error"|"notice">):boolean {
  return m?.role==="assistant" && !m.error && !m.notice?.startsWith("Stopped.") && !!m.content.trim();
}

export function spokenReply(m:Pick<Message,"content"|"actions"|"files"|"sources">):string {
  const intro=read(Lexer.lex(m.content || "",{gfm:true}))
    .replace(/\[\d{1,3}\]/g,"").replace(/&amp;/g," and ").replace(/&(?:lt|gt|quot|nbsp);/g," ")
    .replace(/\b(?:https?:\/\/|www\.)\S+/gi,reference("link"))
    .replace(/\s+([.,!?])/g,"$1").replace(/\.{2,}/g,".").replace(/\s+/g," ").trim();
  const parts=[intro];
  const images=m.actions?.filter(a=>a.shot).length ?? 0;
  if(images) parts.push(reference(images===1?"image":"images"));
  if(m.files?.length) parts.push(reference(m.files.length===1?"file":"files"));
  if(m.actions?.some(a=>a.change || a.changes?.length)) parts.push(reference("project changes"));
  if(m.sources?.length) parts.push(reference("sources"));
  const spoken=parts.filter(Boolean).join(" ");
  return /[a-z0-9]/i.test(spoken) ? spoken : reference("details");
}
