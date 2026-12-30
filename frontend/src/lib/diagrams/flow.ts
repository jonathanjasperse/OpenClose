// Boxes and arrows. This reads the part of Mermaid that models use for
// flowcharts, states and mind maps, and the app's older format of one path
// per line such as Sun -> Plants -> Animals. Labels are only ever text.
import { folded, layered, tree, type Link, type Placed, type Point } from "./layout";
import { packed, type Way } from "./pack";
import { esc, label, measure, round, write, type Label } from "./text";

type Shape = "box" | "round" | "pill" | "circle" | "decision" | "store" | "start" | "end";
interface Node { id: string; text: string; shape: Shape; group: number; branch?: number }
interface Edge { from: number; to: number; text: string; dashed: boolean; thick: boolean; head: boolean; tail: boolean }
export interface Flow { nodes: Node[]; edges: Edge[]; groups: string[] }

export const colors = ["#80cbff", "#ffc778", "#65dece", "#fc9eb8", "#aedcec"];
const LINE = "#a0a8b2", CARD = "#121416";

/** A label as plain text: Mermaid's quotes, line breaks and icons are taken
 *  care of, and everything else stays as it was written. */
export function clean(text: string): string {
  return text.trim().replace(/^(["'`]+)([\s\S]*)\1$/, "$2")
    .replace(/<br\s*\/?>|\\n/gi, "\n").replace(/<\/?(?:b|i|em|strong|small|u|code|span|div|p)(?:\s[^>]*)?>/gi, "")
    .replace(/\bfa[bsrl]?:fa-[\w-]+/g, "").replace(/\*\*|`/g, "")
    .replace(/#quot;|&quot;/g, '"').replace(/&lt;|#lt;/g, "<").replace(/&gt;|#gt;/g, ">").replace(/&nbsp;/g, " ").replace(/&amp;|#amp;/g, "&").trim();
}

const shapes: [open: string, close: string, shape: Shape][] = [
  ["(((", ")))", "circle"], ["((", "))", "circle"], ["([", "])", "pill"], ["[(", ")]", "store"], ["[[", "]]", "box"],
  ["{{", "}}", "round"], ["[/", "/]", "box"], ["[\\", "\\]", "box"], ["[/", "\\]", "box"], ["[\\", "/]", "box"],
  ["[", "]", "box"], ["(", ")", "round"], ["{", "}", "decision"], [">", "]", "box"],
];

// With words on the arrow: -- yes -->, == yes ==>, -. yes .->
const worded = /^(<)?(--|==|-\.)(?![->=.])\s*([^|>]+?)\s*(-{2,}|={2,}|\.+-)(>|[xo](?=\s))?/;
const plain = /^(<)?(-+(?=>)|-{2,}|={2,}|-\.+-+)(>|[xo](?=[\s|]))?/;

interface Arrow { text: string; dashed: boolean; thick: boolean; head: boolean; tail: boolean }

/** Splits "A -->|yes| B --> C" into its boxes and the arrows between them,
 *  leaving arrows inside brackets and quotes alone. */
function split(line: string, strict: boolean): { parts: string[]; arrows: Arrow[] } {
  const parts: string[] = [], arrows: Arrow[] = [];
  let depth = 0, quote = false, from = 0;
  for (let i = 0; i < line.length; i++) {
    const c = line[i];
    if (c === '"') { quote = !quote; continue; }
    if (quote) continue;
    if ("[({".includes(c)) depth++;
    else if ("])}".includes(c)) depth = Math.max(0, depth - 1);
    if (depth || !"-=<→".includes(c)) continue;
    const rest = line.slice(i);
    let size = 0, arrow: Arrow | undefined;
    const w = strict ? worded.exec(rest) : null, p = plain.exec(rest);
    if (c === "→") { size = 1; arrow = { text: "", dashed: false, thick: false, head: true, tail: false }; }
    else if (w) { size = w[0].length; arrow = { text: w[3], dashed: w[2] === "-.", thick: w[2] === "==", head: !!w[5], tail: !!w[1] }; }
    else if (p) { size = p[0].length; arrow = { text: "", dashed: p[2].includes("."), thick: p[2][0] === "=", head: !!p[3], tail: !!p[1] }; }
    if (!arrow) continue;
    const said = /^\s*\|([^|]*)\|/.exec(line.slice(i + size));
    if (said) { arrow.text = said[1]; size += said[0].length; }
    parts.push(line.slice(from, i));
    arrows.push(arrow);
    i += size - 1; from = i + 1;
  }
  parts.push(line.slice(from));
  return { parts, arrows };
}

/** Takes "A & B" apart, or "Sun + Water" in the older format. */
function together(part: string, strict: boolean): string[] {
  const out = [""];
  let depth = 0, quote = false;
  for (const piece of part.split(strict ? /(\s&\s)/ : /(\s\+\s)/)) {
    if (/^\s[&+]\s$/.test(piece) && !depth && !quote) { out.push(""); continue; }
    out[out.length - 1] += piece;
    for (const c of piece) {
      if (c === '"') quote = !quote;
      else if (!quote) depth += "[({".includes(c) ? 1 : "])}".includes(c) ? -1 : 0;
    }
  }
  return out.map((s) => s.trim());
}

const ignored = /^(?:style|classDef|class|linkStyle|click|direction|accTitle|accDescr|title|%%|note\b|end note)/;

export function parseFlow(lines: string[], strict: boolean): Flow | undefined {
  const flow: Flow = { nodes: [], edges: [], groups: [] };
  const groupIds: string[] = [], inside: number[] = [], loose: [string, string, Arrow][] = [];
  const heading = (line: string) => /^subgraph\s+(?:([^\s[("]+)\s*[[(]\s*(.+?)\s*[\])]|(.+))$/.exec(line);
  for (const line of lines) {
    const m = heading(line);
    if (m) { groupIds.push(m[1] ?? clean(m[3])); flow.groups.push(clean(m[2] ?? m[3])); }
  }
  let opened = 0;

  const node = (part: string): string => {
    let id = part.replace(/:::[\w-]+$/, ""), text: string | undefined, shape: Shape = "box";
    const made = /^([\w.-]+)@\{([\s\S]*)\}$/.exec(id);
    if (made) {
      id = made[1];
      text = /label\s*:\s*("[^"]*"|[^,}]+)/.exec(made[2])?.[1];
      const kind = /shape\s*:\s*["']?([\w-]+)/.exec(made[2])?.[1] ?? "";
      shape = /diam|decision|question/.test(kind) ? "decision" : /cyl|db|database|disk|das/.test(kind) ? "store" : /stadium|pill|terminal/.test(kind) ? "pill" : /circ/.test(kind) ? "circle" : /round|event/.test(kind) ? "round" : "box";
    } else {
      const at = id.search(strict ? /[[({>]/ : /[[{]|\(\[/);
      const found = at < 0 ? undefined : shapes.find(([open, close]) => id.startsWith(open, at) && id.endsWith(close) && id.length >= at + open.length + close.length);
      // "f(x) of time (slow)" is all text, and so is "Heat (slow)" in the older format.
      if (found && !/\S\s+\S/.test(id.slice(0, at)) && (strict || !/\w\s+$/.test(id.slice(0, at)))) {
        text = id.slice(at + found[0].length, id.length - found[1].length);
        shape = found[2];
        id = id.slice(0, at).trim() || clean(text);
      }
    }
    if (!id || (text !== undefined && !clean(text))) return "";
    if (groupIds.includes(id) && text === undefined) return id;
    let n = flow.nodes.find((o) => o.id === id);
    if (!n) flow.nodes.push(n = { id, text: clean(id), shape, group: -1 });
    if (text !== undefined) { n.text = clean(text); n.shape = shape; }
    if (n.group < 0 && inside.length) n.group = inside[inside.length - 1];
    return id;
  };

  for (const line of lines) {
    if (heading(line)) { inside.push(opened++); continue; }
    if (strict && /^end\b/.test(line)) { inside.pop(); continue; }
    if (strict && ignored.test(line)) continue;
    const { parts, arrows } = split(line, strict);
    if (!arrows.length && !strict) return;
    const names = parts.map((p) => together(p, strict).map(node));
    if (names.some((list) => list.some((s) => !s))) { if (strict) continue; return; }
    arrows.forEach((arrow, i) => {
      for (const a of names[i]) for (const b of names[i + 1]) loose.push([a, b, arrow]);
    });
  }

  // An arrow to or from a whole group goes to its first box or from its last.
  const find = (id: string, last: boolean) => {
    const at = flow.nodes.findIndex((n) => n.id === id);
    if (at >= 0) return at;
    const members = flow.nodes.flatMap((n, i) => n.group === groupIds.indexOf(id) ? [i] : []);
    return members[last ? members.length - 1 : 0] ?? -1;
  };
  for (const [a, b, arrow] of loose) {
    const from = find(a, true), to = find(b, false), text = clean(arrow.text);
    if (from < 0 || to < 0 || from === to || flow.edges.some((e) => e.from === from && e.to === to && e.text === text)) continue;
    flow.edges.push({ ...arrow, from, to, text });
  }
  return check(flow);
}

const check = (flow: Flow) =>
  !flow.nodes.length || flow.nodes.length > 60 || flow.edges.length > 110 || (flow.nodes.length > 1 && !flow.edges.length && !flow.groups.length) ||
  flow.nodes.some((n) => n.text.length > 160) || flow.edges.some((e) => e.text.length > 80) ? undefined : flow;

/** Mermaid's stateDiagram, where [*] is where it starts and where it ends. */
export function parseStates(lines: string[]): Flow | undefined {
  const flow: Flow = { nodes: [], edges: [], groups: [] }, inside: number[] = [], names = new Map<string, string>();
  const node = (id: string, text = "", shape: Shape = "round") => {
    let at = flow.nodes.findIndex((n) => n.id === id);
    if (at < 0) at = flow.nodes.push({ id, text: names.get(id) ?? id, shape, group: inside[inside.length - 1] ?? -1 }) - 1;
    if (text) flow.nodes[at].text = clean(text);
    return at;
  };
  let note = false;
  for (const line of lines) {
    if (note) { note = !/^end note/.test(line); continue; }
    if (/^note\b/.test(line)) { note = !line.includes(":"); continue; }
    const named = /^state\s+"([^"]+)"\s+as\s+([\w.-]+)/.exec(line), block = /^state\s+(?:"([^"]+)"\s+as\s+)?([\w.-]+)\s*\{$/.exec(line);
    const choice = /^state\s+([\w.-]+)\s+<<(\w+)>>/.exec(line);
    if (block) { inside.push(flow.groups.push(clean(block[1] ?? block[2])) - 1); continue; }
    if (named) { names.set(named[2], clean(named[1])); node(named[2], named[1]); continue; }
    if (choice) { node(choice[1], choice[2] === "choice" ? "?" : " ", choice[2] === "choice" ? "decision" : "round"); continue; }
    if (line === "}") { inside.pop(); continue; }
    const move = /^(\[\*\]|[\w.-]+)\s*-+>\s*(\[\*\]|[\w.-]+)\s*(?::\s*(.*))?$/.exec(line);
    if (move) {
      const g = inside[inside.length - 1] ?? "";
      const from = move[1] === "[*]" ? node("[start" + g, " ", "start") : node(move[1]), to = move[2] === "[*]" ? node("[end" + g, " ", "end") : node(move[2]);
      if (from !== to) flow.edges.push({ from, to, text: clean(move[3] ?? ""), dashed: false, thick: false, head: true, tail: false });
      continue;
    }
    const said = /^([\w.-]+)\s*:\s*(.+)$/.exec(line);
    if (said) node(said[1], said[2]);
  }
  for (const n of flow.nodes) n.text = names.get(n.id) ?? n.text;
  return check(flow);
}

/** Mermaid's mindmap: what is indented more belongs to the line above. */
export function parseMindmap(lines: string[]): Flow | undefined {
  const flow: Flow = { nodes: [], edges: [], groups: [] }, open: { depth: number; at: number }[] = [];
  let branches = 0;
  for (const raw of lines) {
    // Models also write lists, or arrows as in a flowchart.
    const line = raw.trim().replace(/^(?::+|[-*+]\s)\s*/, "").replace(/^[-.=]+>\s*(?:\|([^|]*)\|)?/, "$1"), depth = raw.length - raw.trimStart().length;
    if (!line || /^icon\(/.test(line)) continue;
    // Brackets are a shape only right after a name without spaces.
    const at = line.search(/[[({)]/), found = at < 0 || /\s/.test(line.slice(0, at)) ? undefined : shapes.find(([a, b]) => line.startsWith(a, at) && line.endsWith(b));
    const text = clean(found ? line.slice(at + found[0].length, line.length - found[1].length) : line);
    if (!text) continue;
    while (open.length && open[open.length - 1].depth >= depth) open.pop();
    if (!open.length && flow.nodes.length) open.push({ depth: -1, at: 0 });
    if (open.length === 1) branches++;
    const id = flow.nodes.push({ id: String(flow.nodes.length), text, shape: open.length ? "round" : "pill", group: -1, branch: open.length ? branches : 0 }) - 1;
    if (open.length) flow.edges.push({ from: open[open.length - 1].at, to: id, text: "", dashed: false, thick: false, head: false, tail: false });
    open.push({ depth, at: id });
  }
  return check(flow);
}

interface Drawn { w: number; h: number; body: string }
const MARGIN = 6;

/** Works out the ways to draw a flow, and gives back a function that draws
 *  the one that is easiest to read in a space of a given size. */
export function drawFlow(flow: Flow): (space: { w: number; h: number }) => Drawn {
  const labels = flow.nodes.map((n) => label(n.text, n.shape === "decision" ? 124 : n.text.length > 60 ? 200 : 158));
  const boxes = flow.nodes.map((n, i) => ({ ...size(n.shape, labels[i], n.branch ? 14 : 22), group: n.group }));
  const words = flow.edges.map((e) => e.text ? label(e.text, 130, 12.5, 500, "#d5dae0") : undefined);
  const links: Link[] = flow.edges.map((e, i) => ({ from: e.from, to: e.to, tail: e.tail, label: words[i] && { w: words[i]!.w + 14, h: words[i]!.h + 4 } }));
  const titles = flow.groups.map((t) => measure(t, 12.5, 600));
  const map = flow.nodes[0].branch !== undefined;
  const whole: Placed[] = map ? [tree(boxes, links, 1), tree(boxes, links, 2)] : [layered(boxes, links, titles, false), layered(boxes, links, titles, true)];
  if (!map && !flow.groups.length && boxes.length > 3) for (let k = 2; k < Math.min(boxes.length, 8); k++) {
    const way = folded(boxes, links, k);
    if (way) whole.push(way);
  }
  const ways: Way[] = whole.map((p) => ({ w: p.w, h: p.h, place: () => p }));
  if (!map) ways.push(...packed(boxes, links, titles, [270, 320, 370, 430, 500, 580, 680, 800], flow.nodes.map((n) => n.shape === "box" || n.shape === "round")));
  // The one shown largest wins, and between equals the one that takes less
  // of the page.
  const score = (p: Way, space: { w: number; h: number }) => Math.min(1, space.w / (p.w + MARGIN * 2), space.h / (p.h + MARGIN * 2)) - 0.16 * Math.min(1, p.h / space.h);
  return (space) => {
    // The plain ways come first in the list, and need no arrows worked out.
    const left = [...ways];
    for (;;) {
      const way = left.reduce((a, b) => score(b, space) > score(a, space) + 0.02 ? b : a), p = way.place();
      if (p) return paint(flow, p, boxes, labels, words);
      left.splice(left.indexOf(way), 1);
    }
  };
}

function size(shape: Shape, l: Label, room: number): { w: number; h: number } {
  if (shape === "start" || shape === "end") return { w: 20, h: 20 };
  const w = Math.max(72, l.w + 32), h = l.h + room;
  if (shape === "decision") {
    const wide = Math.max(96, l.w * 1.55 + 34);
    return { w: wide, h: Math.max(56, l.h / (1 - Math.min(0.64, l.w / wide)) + 14) };
  }
  if (shape === "circle") { const d = Math.max(l.w + 26, l.h + 30, 58); return { w: d, h: Math.min(d, l.h + 44) }; }
  if (shape === "store") return { w, h: h + 14 };
  return { w: shape === "pill" ? w + 8 : w, h };
}

/** How far the edge of a shape is from its middle, up and down at dx to the
 *  side, or sideways at dy up or down. */
function reach(shape: Shape, w: number, h: number, dx: number, dy: number): Point {
  if (shape === "decision") return [w / 2 * (1 - Math.abs(dy) / (h / 2)), h / 2 * (1 - Math.abs(dx) / (w / 2))];
  if (shape === "circle" || shape === "start" || shape === "end") {
    return [w / 2 * Math.sqrt(Math.max(0, 1 - (dy / (h / 2)) ** 2)), h / 2 * Math.sqrt(Math.max(0, 1 - (dx / (w / 2)) ** 2))];
  }
  return [w / 2, h / 2];
}

function paint(flow: Flow, p: Placed, boxes: { w: number; h: number }[], labels: Label[], words: (Label | undefined)[]): Drawn {
  const colour = (i: number) => colors[(flow.nodes[i].branch ?? (flow.nodes[i].group >= 0 ? flow.nodes[i].group : p.row[i])) % colors.length];
  let body = "", said = "";
  p.frames.forEach((f, i) => {
    if (!f.w) return;
    body += `<rect x="${round(f.x)}" y="${round(f.y)}" width="${round(f.w)}" height="${round(f.h)}" rx="14" fill="${colors[i % colors.length]}" fill-opacity=".045" stroke="${colors[i % colors.length]}" stroke-opacity=".34"/>`;
    // Over the arrows, which may come in from above.
    said += `<rect x="${round(f.x + 9)}" y="${round(f.y + 6)}" width="${Math.ceil(measure(flow.groups[i], 12.5, 600)) + 10}" height="19" rx="5" fill="${CARD}" fill-opacity=".8"/>` +
      `<text x="${round(f.x + 14)}" y="${round(f.y + 20)}" font-size="12.5" font-weight="600" fill="#c3c9d0">${esc(flow.groups[i])}</text>`;
  });
  flow.edges.forEach((e, i) => {
    const { points, label: spot } = p.links[i], last = points.length - 1;
    const clip = (n: number, k: number, other: Point, room: number): Point => {
      const [x, y] = points[k], [cx, cy] = p.at[n], { w, h } = boxes[n], [rx, ry] = reach(flow.nodes[n].shape, w, h, x - cx, y - cy);
      const dx = Math.sign(round(other[0] - x)), dy = Math.sign(round(other[1] - y));
      return Math.abs(other[0] - x) > Math.abs(other[1] - y) ? [cx + dx * (rx + room), y] : [x, cy + dy * (ry + room)];
    };
    if (p.links[i].square) {
      const line = points.map((q) => [...q] as Point), l = words[i];
      const back = (k: number, other: Point, by: number): Point => {
        const [x, y] = line[k], far = Math.hypot(other[0] - x, other[1] - y) || 1;
        return [x + (other[0] - x) / far * by, y + (other[1] - y) / far * by];
      };
      const tip = back(last, points[last - 1], 3), foot = back(0, points[1], 3);
      if (e.head) body += arrow(tip, points[last - 1]);
      if (e.tail) body += arrow(foot, points[1]);
      if (e.head) line[last] = back(last, points[last - 1], 9);
      if (e.tail) line[0] = back(0, points[1], 9);
      body += `<path d="${corners(line)}" fill="none" stroke="${LINE}" stroke-width="${e.thick ? 2.8 : 1.6}"${e.dashed ? ' stroke-dasharray="5 5"' : ""}/>`;
      if (l && spot) said += tag(l, spot);
      return;
    }
    const a = clip(e.from, 0, points[1], e.tail ? 3 : 0), b = clip(e.to, last, points[last - 1], e.head ? 3 : 0);
    const sideways = Math.abs(points[1][0] - points[0][0]) > Math.abs(points[1][1] - points[0][1]), axis = sideways ? 0 : 1;
    const way = Math.sign(points[last][axis] - points[0][axis]) || 1;
    // Only the turns that lie between the two ends, with room to straighten
    // out before the arrowhead.
    const line = [a, ...points.slice(1, -1).filter((q) => (q[axis] - a[axis]) * way > 2 && (b[axis] - q[axis]) * way > 8), b];
    const towards = (q: Point, by: number): Point => sideways ? [q[0] + by * way, q[1]] : [q[0], q[1] + by * way];
    const ink = `stroke="${LINE}" stroke-width="${e.thick ? 2.8 : 1.6}"${e.dashed ? ' stroke-dasharray="5 5"' : ""}`;
    body += `<path d="${curve(line, sideways, e.tail ? 6 : 0, e.head ? 6 : 0)}" fill="none" ${ink}/>`;
    if (e.head) body += arrow(b, towards(b, -9));
    if (e.tail) body += arrow(a, towards(a, 9));
    const l = words[i];
    if (l && spot) said += tag(l, spot);
  });
  flow.nodes.forEach((n, i) => { body += outline(n.shape, p.at[i], boxes[i], colour(i)) + (n.text.trim() ? write(labels[i], p.at[i][0], p.at[i][1] + (n.shape === "store" ? 5 : 0)) : ""); });
  return { w: p.w + MARGIN * 2, h: p.h + MARGIN * 2, body: `<g transform="translate(${MARGIN} ${MARGIN})">${body}${said}</g>` };
}

/** The words on an arrow. */
const tag = (l: Label, [x, y]: Point) => `<rect x="${round(x - l.w / 2 - 5)}" y="${round(y - l.h / 2 - 1)}" width="${l.w + 10}" height="${l.h + 2}" rx="6" fill="${CARD}"/>` + write(l, x, y);

/** Straight lines with rounded corners. */
function corners(line: Point[]): string {
  let d = `M${round(line[0][0])} ${round(line[0][1])}`;
  for (let i = 1; i < line.length; i++) {
    const [x, y] = line[i], next = line[i + 1];
    if (!next) { d += `L${round(x)} ${round(y)}`; break; }
    const [px, py] = line[i - 1], a = Math.hypot(x - px, y - py) || 1, b = Math.hypot(next[0] - x, next[1] - y) || 1, r = Math.min(9, a / 2, b / 2);
    d += `L${round(x - (x - px) / a * r)} ${round(y - (y - py) / a * r)}Q${round(x)} ${round(y)} ${round(x + (next[0] - x) / b * r)} ${round(y + (next[1] - y) / b * r)}`;
  }
  return d;
}

/** A smooth line through the points that sets out and arrives straight. */
function curve(points: Point[], sideways: boolean, trimStart: number, trimEnd: number): string {
  const line = points.map((q) => [...q] as Point), last = line.length - 1, axis = sideways ? 0 : 1;
  const way = Math.sign(line[last][axis] - line[0][axis]) || 1;
  line[0][axis] += trimStart * way;
  line[last][axis] -= trimEnd * way;
  let d = `M${round(line[0][0])} ${round(line[0][1])}`;
  for (let i = 1; i <= last; i++) {
    const [x, y] = line[i - 1], [u, v] = line[i];
    if (Math.abs(sideways ? v - y : u - x) < 1.2) d += `L${round(u)} ${round(v)}`;
    else if (sideways) d += `C${round((x + u) / 2)} ${round(y)} ${round((x + u) / 2)} ${round(v)} ${round(u)} ${round(v)}`;
    else d += `C${round(x)} ${round((y + v) / 2)} ${round(u)} ${round((y + v) / 2)} ${round(u)} ${round(v)}`;
  }
  return d;
}

export function arrow([x, y]: Point, [fx, fy]: Point): string {
  const far = Math.hypot(x - fx, y - fy) || 1, dx = (x - fx) / far, dy = (y - fy) / far;
  const bx = x - dx * 9, by = y - dy * 9;
  return `<path d="M${round(x)} ${round(y)}L${round(bx - dy * 5)} ${round(by + dx * 5)}L${round(bx + dy * 5)} ${round(by - dx * 5)}z" fill="${LINE}"/>`;
}

function outline(shape: Shape, [cx, cy]: Point, { w, h }: { w: number; h: number }, color: string): string {
  const x = round(cx - w / 2), y = round(cy - h / 2), W = round(w), H = round(h);
  // Solid underneath, so lines and frames behind don't show through.
  const both = (tag: string) => `<${tag} fill="${CARD}"/><${tag} fill="${color}" fill-opacity=".13" stroke="${color}" stroke-width="1.3" stroke-linejoin="round"/>`;
  switch (shape) {
    case "start": return `<circle cx="${round(cx)}" cy="${round(cy)}" r="8" fill="#e8eaed"/>`;
    case "end": return `<circle cx="${round(cx)}" cy="${round(cy)}" r="9" fill="${CARD}" stroke="#e8eaed" stroke-width="1.6"/><circle cx="${round(cx)}" cy="${round(cy)}" r="4.5" fill="#e8eaed"/>`;
    case "decision": return both(`path d="M${round(cx)} ${y}L${round(cx + w / 2)} ${round(cy)}L${round(cx)} ${round(cy + h / 2)}L${x} ${round(cy)}z"`);
    case "circle": return both(`ellipse cx="${round(cx)}" cy="${round(cy)}" rx="${round(w / 2)}" ry="${round(h / 2)}"`);
    case "store": {
      const body = `M${x} ${y + 7}a${round(w / 2)} 7 0 0 1 ${W} 0V${round(cy + h / 2 - 7)}a${round(w / 2)} 7 0 0 1 ${-W} 0z`;
      return both(`path d="${body}"`) + `<path d="M${x} ${y + 7}a${round(w / 2)} 7 0 0 0 ${W} 0" fill="none" stroke="${color}" stroke-width="1.3"/>`;
    }
    default: return both(`rect x="${x}" y="${y}" width="${W}" height="${H}" rx="${shape === "pill" ? round(h / 2) : shape === "round" ? 16 : 9}"`);
  }
}

