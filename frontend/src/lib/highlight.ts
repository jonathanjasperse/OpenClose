// Colours code by language, for file listings, changes and code in replies.
// Only the languages people commonly work in are bundled, to keep the app small.
import hljs from "highlight.js/lib/core";
import bash from "highlight.js/lib/languages/bash";
import c from "highlight.js/lib/languages/c";
import cmake from "highlight.js/lib/languages/cmake";
import cpp from "highlight.js/lib/languages/cpp";
import csharp from "highlight.js/lib/languages/csharp";
import css from "highlight.js/lib/languages/css";
import diff from "highlight.js/lib/languages/diff";
import dos from "highlight.js/lib/languages/dos";
import dockerfile from "highlight.js/lib/languages/dockerfile";
import go from "highlight.js/lib/languages/go";
import ini from "highlight.js/lib/languages/ini";
import java from "highlight.js/lib/languages/java";
import javascript from "highlight.js/lib/languages/javascript";
import json from "highlight.js/lib/languages/json";
import kotlin from "highlight.js/lib/languages/kotlin";
import less from "highlight.js/lib/languages/less";
import lua from "highlight.js/lib/languages/lua";
import makefile from "highlight.js/lib/languages/makefile";
import markdown from "highlight.js/lib/languages/markdown";
import php from "highlight.js/lib/languages/php";
import powershell from "highlight.js/lib/languages/powershell";
import python from "highlight.js/lib/languages/python";
import ruby from "highlight.js/lib/languages/ruby";
import rust from "highlight.js/lib/languages/rust";
import scss from "highlight.js/lib/languages/scss";
import sql from "highlight.js/lib/languages/sql";
import swift from "highlight.js/lib/languages/swift";
import typescript from "highlight.js/lib/languages/typescript";
import xml from "highlight.js/lib/languages/xml";
import yaml from "highlight.js/lib/languages/yaml";

const languages = {
  bash, c, cmake, cpp, csharp, css, diff, dockerfile, go, ini, java, javascript, json, kotlin, less, lua,
  makefile, markdown, php, powershell, python, ruby, rust, scss, sql, swift, typescript, xml, yaml,
};
for (const [name, lang] of Object.entries(languages)) hljs.registerLanguage(name, lang);

// Batch files, with the two things highlight.js leaves out: comments that
// start with ::, and text in quotes (with any %variables% in it).
hljs.registerLanguage("dos", (h) => {
  const lang = dos(h);
  const variable = lang.contains!.find((m) => typeof m === "object" && m.className === "variable")!;
  lang.contains = [
    h.COMMENT(/^\s*@?::/, /$/),
    { scope: "string", begin: /"/, end: /"|$/, contains: [variable] },
    ...lang.contains!,
  ];
  return lang;
});

// File endings, and names in a reply's ``` fence, that highlight.js does not
// already know as aliases.
const byExt: Record<string, string> = {
  js: "javascript", mjs: "javascript", cjs: "javascript", jsx: "javascript",
  ts: "typescript", mts: "typescript", cts: "typescript", tsx: "typescript",
  html: "xml", htm: "xml", svg: "xml", xml: "xml", vue: "xml", plist: "xml", csproj: "xml", xaml: "xml",
  css: "css", scss: "scss", less: "less",
  json: "json", jsonc: "json", json5: "json",
  py: "python", pyw: "python", go: "go", rs: "rust", rb: "ruby", php: "php", lua: "lua",
  c: "c", h: "c", cc: "cpp", cpp: "cpp", cxx: "cpp", hpp: "cpp", hh: "cpp", hxx: "cpp", ino: "cpp", mm: "cpp",
  cs: "csharp", java: "java", kt: "kotlin", kts: "kotlin", swift: "swift",
  sh: "bash", bash: "bash", zsh: "bash", ps1: "powershell", psm1: "powershell", psd1: "powershell",
  bat: "dos", cmd: "dos",
  sql: "sql", yml: "yaml", yaml: "yaml", toml: "ini", ini: "ini", cfg: "ini", conf: "ini",
  md: "markdown", markdown: "markdown", cmake: "cmake", mk: "makefile", diff: "diff", patch: "diff",
  // Installer scripts read well enough as these.
  iss: "ini", nsi: "bash",
};
const byName: Record<string, string> = {
  "cmakelists.txt": "cmake", makefile: "makefile", dockerfile: "dockerfile", "go.mod": "go",
};

/** The language of a file, from its name, or "" when unknown. */
export function languageOfPath(path: string): string {
  const name = path.split(/[\\/]/).pop()?.toLowerCase() ?? "";
  if (byName[name]) return byName[name];
  const dot = name.lastIndexOf(".");
  return dot > 0 ? byExt[name.slice(dot + 1)] ?? "" : "";
}

const languageNames: Record<string, string> = {
  typescript: "TypeScript", javascript: "JavaScript", css: "CSS", scss: "SCSS", less: "Less", json: "JSON",
  python: "Python", go: "Go", rust: "Rust", ruby: "Ruby", php: "PHP", lua: "Lua", c: "C", cpp: "C++", csharp: "C#",
  java: "Java", kotlin: "Kotlin", swift: "Swift", bash: "Shell script", powershell: "PowerShell", sql: "SQL",
  yaml: "YAML", ini: "Settings", markdown: "Markdown", cmake: "CMake", makefile: "Makefile", diff: "Changes", dockerfile: "Dockerfile",
};

/** What people call the language of a file. */
export function languageName(path: string): string {
  const lang = languageOfPath(path);
  if (lang === "xml") return /\.html?$/i.test(path) ? "HTML" : /\.vue$/i.test(path) ? "Vue" : "XML";
  return languageNames[lang] ?? "Plain text";
}

/** The language a reply's ``` fence names, or "" when it is not one we colour. */
export function languageOfFence(name: string): string {
  const n = name.trim().toLowerCase();
  if (!n) return "";
  if (byExt[n]) return byExt[n];
  return hljs.getLanguage(n) ? n : "";
}

/** The first file name in a line of text, such as an action's label. */
export function pathIn(text: string): string {
  return /([\w.@+-]+[\\/])*[\w@+-]+\.[A-Za-z0-9]+\b/.exec(text)?.[0] ?? "";
}

/** Coloured HTML for some code. The text is escaped. */
export function highlight(code: string, lang: string): string {
  try {
    return hljs.highlight(code, { language: lang, ignoreIllegals: true }).value;
  } catch {
    return escapeHTML(code);
  }
}

// Keywords that steer the flow of a program. The code editor colours them
// apart from the others, as VS Code does.
const control = new Set(("if else elif for foreach while do switch case default break continue return goto " +
  "try catch except finally throw raise import export from await yield defer go select fallthrough call exit trap").split(" "));

/** Coloured HTML for the code editor, which colours code the way VS Code
 *  does: flow keywords get the class ctrl, and in PowerShell the [types]
 *  and $true, $false and $null get the colours VS Code gives them. */
export function editorColours(html: string, lang: string): string {
  html = html.replace(/<span class="hljs-keyword">(\w+)<\/span>/g, (all, word: string) =>
    control.has(word.toLowerCase()) ? `<span class="hljs-keyword ctrl">${word}</span>` : all);
  if (lang === "powershell") {
    html = html
      .replace(/\[<span class="hljs-built_in">(\w+)<\/span>\]/g, '[<span class="hljs-type">$1</span>]')
      .replace(/<span class="hljs-variable">(\$(?:true|false|null))<\/span>/gi, '<span class="hljs-keyword">$1</span>');
  }
  return html;
}

/** Coloured HTML for code in a reply whose fence names no language, when
 *  the language is clear; "" when it is not. */
export function highlightGuess(code: string): string {
  if (code.length > 20000) return "";
  const r = hljs.highlightAuto(code);
  return r.relevance >= 6 ? r.value : "";
}

/** Coloured HTML for each line of some code. Colours that run over several
 *  lines, such as a long comment, are closed and opened again on each line. */
export function highlightLines(code: string, lang: string): string[] {
  const out: string[] = [];
  let open: string[] = [];
  for (const line of highlight(code, lang).split("\n")) {
    let html = open.join("") + line;
    for (const m of line.matchAll(/<span[^>]*>|<\/span>/g)) {
      if (m[0] === "</span>") open.pop();
      else open.push(m[0]);
    }
    html += "</span>".repeat(open.length);
    out.push(html);
    open = [...open];
  }
  return out;
}

export function escapeHTML(s: string) {
  return s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
}
