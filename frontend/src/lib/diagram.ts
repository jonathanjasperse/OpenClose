// Diagrams and charts in replies, drawn by the app from a few lines of text.
// Labels are text, never SVG supplied by the model. A block that can't be
// drawn falls back to the normal fence.
import { colors, drawFlow, parseFlow, parseMindmap, parseStates } from "./diagrams/flow";
import { sequence } from "./diagrams/sequence";
import { esc, label, measure, round, write } from "./diagrams/text";

interface Drawn { w: number; h: number; body: string }
/** The room there is for a diagram: beside a desktop chat, and on a phone or
 *  in a narrow window. The page shows the one that suits it (.wide, .narrow). */
const wide = { w: 730, h: 900 }, narrow = { w: 336, h: 1250 };

function chart(lines: string[], space: { w: number }): Drawn | undefined {
  const bars = lines.map((l) => l.split("|").map((s) => s.trim()));
  if (bars.some((b) => b.length !== 2 || !b[0] || b[0].length > 60 || !/^-?\d+(\.\d+)?$/.test(b[1]) || b[1].length > 12)) return;
  const values = bars.map((b) => Number(b[1])), low = Math.min(0, ...values), high = Math.max(0, ...values);
  const w = Math.min(space.w, 560), names = bars.map((b) => label(b[0], w * 0.32, 13.5)), numbers = bars.map((b) => measure(b[1], 13.5, 600));
  const left = Math.max(...names.map((n) => n.w)) + 14, right = Math.max(...numbers) + 12, scale = (w - left - right) / (high - low || 1);
  let y = 4, body = "";
  bars.forEach(([, raw], i) => {
    const h = Math.max(34, names[i].h + 10), mid = y + h / 2, from = left + (Math.min(0, values[i]) - low) * scale, size = Math.max(2, Math.abs(values[i]) * scale);
    body += write(names[i], left - 14, mid, "end") + `<rect x="${round(from)}" y="${round(mid - 8.5)}" width="${round(size)}" height="17" rx="4.5" fill="${colors[i % colors.length]}"/>` +
      `<text x="${round(from + size + 8)}" y="${round(mid + 4.8)}" font-size="13.5" font-weight="600" fill="#fafafa">${esc(raw)}</text>`;
    y += h;
  });
  return { w, h: y + 4, body };
}

/** The lines that count, with indents kept, and which kind they describe. */
function read(lang: string, body: string): { kind: string; lines: string[] } {
  let lines = body.replace(/^\s*---\n[\s\S]*?\n---\n/, "").split("\n").map((l) => l.trimEnd().replace(/\s*%%.*$/, "").replace(/;$/, "")).filter((l) => l.trim());
  if (lang === "chart") return { kind: "chart", lines: lines.map((l) => l.trim()) };
  const first = /^(flowchart|graph|sequenceDiagram|stateDiagram(?:-v2)?|mindmap|pie)\b/.exec(lines[0]?.trim() ?? "")?.[1];
  if (!first) return { kind: lang === "mermaid" ? "" : "path", lines: lines.map((l) => l.trim()) };
  // "graph LR; A-->B; B-->C" puts everything on one line.
  if (first === "graph" || first === "flowchart") lines = lines.flatMap((l) => l.split(/;\s*/)).filter(Boolean);
  lines = lines.slice(1);
  if (first !== "mindmap") lines = lines.map((l) => l.trim());
  if (first === "pie") {
    return { kind: "chart", lines: lines.flatMap((l) => { const m = /^"([^"]+)"\s*:\s*([\d.]+)$/.exec(l); return m ? [m[1].replaceAll("|", "/") + " | " + m[2]] : []; }) };
  }
  return { kind: first === "graph" ? "flowchart" : first.replace("-v2", ""), lines };
}

function draw(lang: string, body: string): string {
  if (body.length > 9000) return "";
  const { kind, lines } = read(lang, body);
  if (!lines.length || lines.length > 160) return "";
  let one: (space: { w: number; h: number }) => Drawn | undefined;
  if (kind === "chart") one = (space) => lines.length > 40 ? undefined : chart(lines, space);
  else if (kind === "sequenceDiagram") one = (space) => sequence(lines, space);
  else {
    const flow = kind === "path" || kind === "flowchart" ? parseFlow(lines, kind === "flowchart") : kind === "stateDiagram" ? parseStates(lines) : kind === "mindmap" ? parseMindmap(lines) : undefined;
    if (!flow) return "";
    one = drawFlow(flow);
  }
  const a = one(wide), b = one(narrow);
  if (!a || !b) return "";
  const svg = (d: Drawn, name: string) => `<svg xmlns="http://www.w3.org/2000/svg" class="${name}" width="${Math.ceil(d.w)}" height="${Math.ceil(d.h)}" viewBox="0 0 ${Math.ceil(d.w)} ${Math.ceil(d.h)}">${d.body}</svg>`;
  const words = lines.map((l) => l.trim()).join(", ").slice(0, 600);
  return `<figure class="diagram" role="img" tabindex="0" title="Click to enlarge" aria-label="${esc(words)}">` + (a.body === b.body ? svg(a, "any") : svg(a, "wide") + svg(b, "narrow")) + "</figure>";
}

const kept = new Map<string, string>();

/** Draws a fenced block, or gives "" when it can't. While a reply is being
 *  written the last line may be unfinished, so it is left out. */
export function diagram(lang: string, body: string, unfinished = false): string {
  const text = unfinished ? body.slice(0, body.lastIndexOf("\n") + 1) : body, key = lang + "\n" + text;
  let out = kept.get(key);
  if (out === undefined) {
    out = draw(lang, text);
    if (kept.size > 200) kept.clear();
    kept.set(key, out);
  }
  return out || (unfinished && (!text.trim() || read(lang, text).kind) ? '<figure class="diagram"><p>Drawing…</p></figure>' : "");
}
