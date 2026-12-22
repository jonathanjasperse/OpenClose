// Who says what to whom, in order: Mermaid's sequenceDiagram.
import { arrow, clean, colors } from "./flow";
import { label, round, write, type Label } from "./text";

const LINE = "#a0a8b2", CARD = "#121416";
type Row =
  | { kind: "say"; from: number; to: number; text: Label; dashed: boolean; head: boolean }
  | { kind: "note"; from: number; to: number; side: number; text: Label }
  | { kind: "open" | "else"; name: string; text: string }
  | { kind: "close" };

export function sequence(lines: string[], space: { w: number }): { w: number; h: number; body: string } | undefined {
  const ids: string[] = [], names: string[] = [], rows: Row[] = [];
  const who = (id: string, name?: string) => {
    id = id.trim();
    let at = ids.indexOf(id);
    if (at < 0) { at = ids.push(id) - 1; names.push(clean(id)); }
    if (name) names[at] = clean(name);
    return at;
  };
  const max = space.w < 500 ? 118 : 190;
  let open = 0;
  for (const line of lines) {
    let m: RegExpExecArray | null;
    if ((m = /^(?:create\s+)?(?:participant|actor)\s+(.+?)(?:\s+as\s+(.+))?$/.exec(line))) who(m[1], m[2]);
    else if ((m = /^note\s+(over|left of|right of)\s+([^:]+?)\s*:\s*(.+)$/i.exec(line))) {
      const at = m[2].split(",").map((s) => who(s)), side = /left/i.test(m[1]) ? -1 : /right/i.test(m[1]) ? 1 : 0;
      rows.push({ kind: "note", from: Math.min(...at), to: Math.max(...at), side, text: label(clean(m[3]), max, 12.5, 500, "#e6d9b8") });
    } else if ((m = /^(loop|alt|opt|par|critical|break)\b\s*(.*)$/.exec(line))) { rows.push({ kind: "open", name: m[1], text: clean(m[2]) }); open++; }
    else if (open && (m = /^(?:else|and|option)\b\s*(.*)$/.exec(line))) rows.push({ kind: "else", name: "", text: clean(m[1]) });
    else if (/^rect\b/.test(line)) { rows.push({ kind: "open", name: "", text: "" }); open++; }
    else if (/^end\b/.test(line)) { if (open) { rows.push({ kind: "close" }); open--; } }
    else if ((m = /^([^:]+?)\s*(<<)?(--?)(>>|>|x|\))\s*[+-]?\s*([^:]+?)\s*(?::\s*(.*))?$/.exec(line))) {
      rows.push({ kind: "say", from: who(m[1]), to: who(m[5]), text: label(clean(m[6] ?? ""), max, 13, 500, "#e8eaed"), dashed: m[3] === "--", head: m[4] !== ">" });
    }
  }
  while (open--) rows.push({ kind: "close" });
  if (!rows.some((r) => r.kind === "say") || ids.length > 14 || rows.length > 90) return;

  const heads = names.map((n) => label(n, 120, 13.5, 600)), wide = heads.map((l) => Math.max(64, l.w + 28));
  // Columns stand as far apart as the words between them need.
  const gaps = wide.slice(1).map((w, i) => (w + wide[i]) / 2 + 22);
  let right = 0, left = 0;
  const need = (a: number, b: number, w: number) => {
    const have = gaps.slice(a, b).reduce((s, g) => s + g, 0);
    for (let i = a; i < b; i++) gaps[i] += Math.max(0, w - have) / (b - a);
  };
  for (const r of rows) {
    if (r.kind === "say" && r.from !== r.to) need(Math.min(r.from, r.to), Math.max(r.from, r.to), r.text.w + 30);
    else if (r.kind === "say" || (r.kind === "note" && r.side > 0)) {
      const w = r.text.w + (r.kind === "say" ? 48 : 36);
      if (r.to < ids.length - 1) need(r.to, r.to + 1, w + 8); else right = Math.max(right, w - wide[r.to] / 2);
    } else if (r.kind === "note" && r.side < 0) {
      if (r.from) need(r.from - 1, r.from, r.text.w + 44); else left = Math.max(left, r.text.w + 36 - wide[0] / 2);
    } else if (r.kind === "note" && r.to > r.from) need(r.from, r.to, r.text.w - 20);
    else if (r.kind === "note") {
      const over = (r.text.w + 24 - wide[r.from]) / 2;
      if (r.from === 0) left = Math.max(left, over);
      if (r.from === ids.length - 1) right = Math.max(right, over);
    }
  }
  const framed = rows.some((r) => r.kind === "open") ? 16 : 0;
  const x = wide.map((_, i) => 6 + framed + left + wide[0] / 2 + gaps.slice(0, i).reduce((s, g) => s + g, 0));
  const top = Math.max(...heads.map((l) => l.h)) + 18;
  const w = x[x.length - 1] + wide[wide.length - 1] / 2 + right + framed + 6;

  let y = top + 16, back = "", front = "";
  const stack: { y: number; row: number; name: string }[] = [];
  rows.forEach((r, at) => {
    if (r.kind === "say") {
      const { from: a, to: b, text } = r, ink = `fill="none" stroke="${LINE}" stroke-width="1.6"${r.dashed ? ' stroke-dasharray="5 5"' : ""}`;
      if (a === b) {
        const h = Math.max(24, text.h);
        front += `<path d="M${round(x[a])} ${y}h22q8 0 8 8v${h - 16}q0 8 -8 8h-14" ${ink}/>` + arrow([x[a] + 2, y + h], [x[a] + 20, y + h]) + write(text, x[a] + 40, y + h / 2, "start");
        y += h + 20;
      } else {
        const side = Math.sign(x[b] - x[a]);
        y += text.h + (text.h ? 4 : 0);
        front += write(text, (x[a] + x[b]) / 2, y - text.h / 2 - 5) + `<path d="M${round(x[a])} ${y}H${round(x[b] - side * (r.head ? 8 : 1))}" ${ink}/>` + (r.head ? arrow([x[b] - side * 2, y], [x[a], y]) : "");
        y += 22;
      }
    } else if (r.kind === "note") {
      const half = r.to > r.from ? (x[r.to] - x[r.from]) / 2 + 26 : r.text.w / 2 + 12, h = r.text.h + 12;
      const mid = r.side ? x[r.from] + r.side * (half + 12) : (x[r.from] + x[r.to]) / 2;
      front += `<rect x="${round(mid - half)}" y="${y - 4}" width="${round(half * 2)}" height="${h}" rx="7" fill="#2a2519" stroke="#ffc778" stroke-opacity=".45"/>` + write(r.text, mid, y - 4 + h / 2);
      y += h + 14;
    } else if (r.kind === "open") {
      stack.push({ y, row: at, name: r.name });
      if (r.name) {
        const tag = label(r.name, 90, 12, 600, "#e8eaed"), inset = 6 + (stack.length - 1) * 5, said = r.text ? label(r.text, w - 120, 12.5, 500, "#c3c9d0") : undefined;
        front += `<rect x="${inset}" y="${y}" width="${tag.w + 18}" height="21" rx="7" fill="#2b2f35"/>` + write(tag, inset + 9 + tag.w / 2, y + 10.5) + (said ? write(said, inset + tag.w + 28, y + 10.5, "start") : "");
      }
      y += r.name ? 38 : 12;
    } else if (r.kind === "else") {
      const inset = 6 + (stack.length - 1) * 5;
      y += 2;
      back += `<path d="M${inset} ${y}H${round(w - inset)}" stroke="#454b54" stroke-dasharray="4 5"/>`;
      if (r.text) front += write(label(r.text, w - 60, 12.5, 500, "#c3c9d0"), inset + 12, y + 14, "start");
      y += r.text ? 36 : 18;
    } else {
      const s = stack.pop()!, inset = 6 + stack.length * 5;
      back += `<rect x="${inset}" y="${round(s.y)}" width="${round(w - inset * 2)}" height="${round(y - s.y)}" rx="10" fill="#fff" fill-opacity=".025" stroke="#454b54"/>`;
      y += 14;
    }
  });
  y += 2;
  const people = heads.map((l, i) => {
    const box = `rect x="${round(x[i] - wide[i] / 2)}" y="6" width="${round(wide[i])}" height="${top - 6}" rx="9"`, color = colors[i % colors.length];
    return `<path d="M${round(x[i])} ${top}V${round(y)}" stroke="#565d67" stroke-dasharray="3 5"/><${box} fill="${CARD}"/><${box} fill="${color}" fill-opacity=".13" stroke="${color}" stroke-width="1.3"/>` + write(l, x[i], 6 + (top - 6) / 2);
  }).join("");
  return { w, h: y + 6, body: back + people + front };
}

