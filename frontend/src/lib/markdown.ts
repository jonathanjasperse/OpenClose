import { Marked, type Tokens } from "marked";
import { calculator } from "./calculator";
import { diagram } from "./diagram";
import DOMPurify from "dompurify";
import { codeBlock, type CodeButtons } from "./codeblock";
import { editorColours, highlight, languageOfFence } from "./highlight";

const esc = (s: string) =>
  s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");

const SHEET_LANGS = new Set(["sheet", "xlsx", "excel", "spreadsheet", "workbook"]);
const GRID_ICON =
  '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><rect x="3" y="3" width="18" height="18" rx="2"/><path d="M3 9h18M3 15h18M9 3v18"/></svg>';

// Pictures are downloaded by the desktop search tool, never by arbitrary
// model-supplied markup. This also keeps the mobile message port isolated.
const safeText = {
  html(token: Tokens.HTML | Tokens.Tag) { return esc(token.text); },
  image(token: Tokens.Image) { return esc(token.text); },
};
const inner = new Marked({ gfm: true, breaks: false });
inner.use({ renderer: safeText });

/** Renders a ```sheet block as a spreadsheet-looking preview. */
function renderSheet(body: string): string {
  const lines = body.split("\n");
  let file = "";
  const parts: string[] = [];
  let table: string[] = [];
  const flush = () => {
    if (!table.length) return;
    let html = inner.parse(table.join("\n")) as string;
    html = html.replace(/<td>(=[^<]*)<\/td>/g, '<td class="formula">$1</td>');
    parts.push(html);
    table = [];
  };
  for (const raw of lines) {
    const line = raw.trim();
    if (line.startsWith("|")) { table.push(line); continue; }
    flush();
    if (!line) continue;
    const f = /^(?:file(?:\s*name)?|workbook)\s*:\s*(.+)$/i.exec(line);
    if (f) { file = f[1].replace(/\((edit|new)\)/i, "").trim(); continue; }
    const s = /^#{0,4}\s*(?:new\s+|update\s+)?(?:sheet|tab)\s*[:\-]?\s*["“']?([^"”']+?)["”']?\s*(?:\(.*\))?$/i.exec(line)
      || /^#{2,4}\s+(.+)$/.exec(line);
    if (s) { parts.push(`<div class="sheet-tab">${GRID_ICON}${esc(file ? file + " · " : "")}${esc(s[1])}</div>`); continue; }
    parts.push(`<div class="sheet-cmd">${esc(line)}</div>`);
  }
  flush();
  if (!parts.length || !parts[0].startsWith('<div class="sheet-tab"')) {
    parts.unshift(`<div class="sheet-tab">${GRID_ICON}${esc(file || "Spreadsheet")}</div>`);
  }
  return `<div class="sheet-block">${parts.join("")}</div>`;
}

const md = new Marked({ gfm: true, breaks: false });
md.use({
  renderer: {
    ...safeText,
    code(token: Tokens.Code) {
      const lang = (token.lang || "").trim().split(/\s+/)[0].toLowerCase();
      const unfinished = writing && !/\n\s*[`~]{3,}\s*$/.test(token.raw);
      if (lang === "mermaid" || lang === "diagram" || lang === "chart") {
        const visual = diagram(lang, token.text, unfinished);
        if (visual) return visual;
      }
      if (lang === "calculator" || lang === "calc") {
        const works = calculator(token.text, unfinished);
        if (works) return works;
      }
      if (SHEET_LANGS.has(lang)) return renderSheet(token.text);
      return codeBlock(token.text, lang, buttons, unfinished);
    },
  },
  extensions: [
    {
      name: "cite",
      level: "inline",
      start(src: string) {
        const i = src.search(/\[\d{1,2}\]/);
        return i < 0 ? undefined : i;
      },
      tokenizer(src: string) {
        const m = /^\[(\d{1,2})\](?![(:])/.exec(src);
        if (m) return { type: "cite", raw: m[0], n: m[1] } as any;
        return undefined;
      },
      renderer(token: any) {
        return `<a class="cite" data-cite="${token.n}">${token.n}</a>`;
      },
    },
  ],
});

const cache = new Map<string, string>();
let writing = false; // the reply being rendered isn't finished yet
let buttons: CodeButtons = "word";

export function renderMarkdown(text: string, live = false, code: CodeButtons = "word"): string {
  const key = (live ? "live" : "done") + code + text;
  const hit = cache.get(key);
  if (hit) return hit;
  writing = live;
  buttons = code;
  const html = DOMPurify.sanitize(md.parse(text) as string, { ADD_ATTR: ["data-cite", "data-copy", "target"], FORBID_TAGS: ["style","image","img","use","iframe","form","video","audio"], FORBID_ATTR: ["style","src","srcset"] });
  if (cache.size > 300) cache.clear();
  cache.set(key, html);
  return html;
}

// ---- documents
// The code editor shows a markdown file the way GitHub does: headings that
// links can jump to, tables, task lists, coloured code and GitHub's alert
// boxes (Obsidian's callouts too). Nothing is fetched from the web: pictures
// from the web are left out, and pictures in the project are loaded from it
// by the editor (data-src holds their path).

/** The anchor GitHub gives a heading, such as "getting-started". */
export function headingSlug(text: string): string {
  return text.trim().toLowerCase().replace(/<[^>]*>/g, "").replace(/&[#\w]+;/g, "").replace(/[^\p{L}\p{N}\s_-]/gu, "").replace(/\s/g, "-");
}

let slugs = new Map<string, number>();
const doc = new Marked({ gfm: true, breaks: false });
doc.use({
  renderer: {
    code(token: Tokens.Code) {
      const known = languageOfFence((token.lang || "").trim().split(/\s+/)[0]);
      const body = known ? editorColours(highlight(token.text, known), known) : esc(token.text);
      return `<pre class="lang-${known || "none"}"><code>${body}</code></pre>`;
    },
    heading(this: any, token: Tokens.Heading) {
      const html = this.parser.parseInline(token.tokens) as string;
      let slug = headingSlug(html) || "section";
      const seen = slugs.get(slug) ?? 0;
      slugs.set(slug, seen + 1);
      if (seen) slug += "-" + seen;
      return `<h${token.depth} data-anchor="${esc(slug)}">${html}</h${token.depth}>`;
    },
  },
});

const alertNames: Record<string, string> = {
  note: "Note", tip: "Tip", important: "Important", warning: "Warning", caution: "Caution",
  info: "Info", todo: "To do", hint: "Tip", success: "Done", question: "Question", danger: "Danger",
  bug: "Bug", example: "Example", quote: "Quote", abstract: "Summary", summary: "Summary", failure: "Failed", error: "Error",
};
// What each kind of alert looks like: GitHub's five, and Obsidian's others
// drawn as the nearest of them.
const alertLook: Record<string, string> = {
  note: "note", info: "note", todo: "note", abstract: "note", summary: "note", quote: "note", example: "important",
  tip: "tip", hint: "tip", success: "tip", important: "important", question: "important",
  warning: "warning", caution: "caution", danger: "caution", bug: "caution", failure: "caution", error: "caution",
};

/** Turns > [!NOTE] blocks into alert boxes. */
function alerts(html: string): string {
  return html.replace(/<blockquote>\s*<p>\[!(\w+)\][+-]?[ \t]*([^\n<]*)\n?/gi, (all, kind: string, title: string) => {
    const k = kind.toLowerCase();
    if (!alertLook[k]) return all;
    return `<blockquote class="alert" data-kind="${alertLook[k]}"><p class="alert-title">${title.trim() || alertNames[k]}</p><p>`;
  }).replace(/<p><\/p>/g, "");
}

/** Resolves a link in a file at `from` to a path in the project, or "" when
 *  it leads out of the project. */
export function projectPath(from: string, href: string): string {
  const parts = from.split("/").slice(0, -1);
  for (const part of decodeURI(href).split(/[?#]/)[0].split("/")) {
    if (part === "" || part === ".") continue;
    if (part === "..") { if (!parts.length) return ""; parts.pop(); } else parts.push(part);
  }
  return parts.join("/");
}

const remote = /^(?:[a-z][a-z0-9+.-]*:|\/\/)/i;

/** A markdown file as GitHub shows it, as safe HTML. `path` is the file's
 *  place in the project, to find its pictures. */
export function renderDocument(text: string, path: string): string {
  slugs = new Map();
  const clean = DOMPurify.sanitize(alerts(doc.parse(text) as string), {
    ADD_ATTR: ["data-anchor", "data-kind"],
    // Nothing that could load from the web on its own.
    FORBID_TAGS: ["style", "video", "audio", "source", "track", "picture", "iframe", "object", "embed", "image", "use", "form"],
    FORBID_ATTR: ["style", "srcset", "background", "poster"],
  });
  // An inert copy, where pictures don't load, to set them up.
  const page = new DOMParser().parseFromString(`<body>${clean}</body>`, "text/html");
  for (const img of [...page.querySelectorAll("img")]) {
    const src = img.getAttribute("src") ?? "";
    img.removeAttribute("src");
    if (src.startsWith("data:image/")) { img.setAttribute("src", src); continue; }
    if (!src || remote.test(src)) {
      const note = page.createElement("span");
      note.className = "md-remote";
      note.title = src;
      note.textContent = img.getAttribute("alt") || "Picture";
      img.replaceWith(note);
      continue;
    }
    img.setAttribute("data-src", projectPath(path, src));
  }
  for (const link of page.querySelectorAll("a[href]")) if (!link.getAttribute("title")) link.setAttribute("title", link.getAttribute("href")!);
  for (const box of page.querySelectorAll("input")) {
    if (box.getAttribute("type") !== "checkbox") box.remove();
    else box.setAttribute("disabled", "");
  }
  return page.body.innerHTML;
}
