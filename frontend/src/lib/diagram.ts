// A small, data-only diagram format. Labels are text, never SVG supplied by
// the model. An invalid or unfinished block falls back to the normal fence.
const colors = ["#80cbff", "#ffc778", "#65dece", "#fc9eb8", "#aedcec"];
const esc = (s: string) => s.replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;").replaceAll('"', "&quot;");
const svg = (width: number, height: number, body: string, label: string) =>
  `<figure class="diagram"><svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="${height}" viewBox="0 0 ${width} ${height}" role="img" aria-label="${esc(label)}" font-family="sans-serif" font-size="14" fill="#fafafa">${body}</svg></figure>`;

function chart(lines: string[]) {
  const bars = lines.map(l => l.split("|").map(s => s.trim()));
  if (bars.some(b => b.length !== 2 || !b[0] || b[0].length > 28 || !/^-?\d+(\.\d+)?$/.test(b[1]) || b[1].length > 12)) return "";
  const values = bars.map(b => Number(b[1]));
  const low = Math.min(0, ...values), high = Math.max(0, ...values);
  const scale = 300 / (high - low || 1);
  const zero = 10 - low * scale;
  return svg(320, bars.length * 54 + 8, bars.map(([label, raw], i) => {
    const y = 54*i + 21, w = values[i]*scale;
    return `<text x="10" y="${y}">${esc(label)}</text><text x="310" y="${y}" text-anchor="end">${raw}</text>` +
      `<rect x="${zero + Math.min(w, 0)}" y="${y+9}" width="${Math.abs(w)}" height="11" rx="4" fill="${colors[i % colors.length]}"/>`;
  }).join(""), lines.join(", "));
}

export function diagram(lang: string, body: string): string {
  if (body.length > 2048) return "";
  const lines = body.split("\n").map(s => s.trim()).filter(Boolean);
  if (!lines.length || lines.length > 20) return "";
  if (lang === "chart") return chart(lines);
  const labels: string[] = [], edges: [number, number][] = [];
  for (const line of lines) {
    const path = line.split(/-+>|→/).map(s => s.trim());
    if (path.length < 2 || path.some(s => !s || s.length > 32)) return "";
    let prev = -1;
    for (const name of path) {
      if (!labels.includes(name)) labels.push(name);
      const id = labels.indexOf(name);
      if (prev >= 0 && prev !== id && !edges.some(([a,b]) => a === prev && b === id)) edges.push([prev, id]);
      prev = id;
    }
  }
  if (labels.length > 20 || edges.length > 32 || !edges.length) return "";

  // Place a node below its last parent. For cycles, use the first remaining
  // node as a starting point and route return arrows around the right side.
  const level: number[] = [], rows: number[][] = [];
  const pending = new Set(labels.keys());
  while (pending.size) {
    let next = [...pending].filter(i => !edges.some(([a,b]) => b === i && pending.has(a)));
    if (!next.length) next = [[...pending][0]];
    for (const i of next) {
      pending.delete(i);
      level[i] = rows.length;
    }
    rows.push(next);
  }
  const width = Math.max(300, Math.max(...rows.map(r => r.length))*166);
  const pos = (i: number) => {
    const row = rows[level[i]];
    return [width/2 + (row.indexOf(i) - (row.length - 1)/2)*166, level[i]*102 + 46];
  };
  let content = "";
  edges.forEach(([a,b]) => {
    const [x,y] = pos(a), [u,v] = pos(b);
    const path = level[b] === level[a]+1 ?
      `M${x} ${y+29} C${x} ${y+53} ${u} ${v-53} ${u} ${v-36}` :
      `M${x} ${y+29} v12 H${width+2} V${v-44} H${u} V${v-36}`;
    content += `<path d="${path}" fill="none" stroke="#a0a8b2" stroke-width="1.6"/><path d="M${u-5} ${v-37} h10 l-5 8 z" fill="#a0a8b2"/>`;
  });
  labels.forEach((name,i) => {
    const [x,y] = pos(i), color = colors[i%colors.length];
    content += `<rect x="${x-76}" y="${y-28}" rx="13" width="152" height="56" stroke="${color}" fill="${color}" fill-opacity=".13"/>`;
    let at = name.lastIndexOf(" ", 18);
    if (at < name.length-17) at = 16;
    const parts = name.length > 17 ? [name.slice(0,at),name.slice(at).trim()] : [name];
    parts.forEach((s,j) => {
      const fit = s.length > 13 ? ' textLength="128" lengthAdjust="spacingAndGlyphs"' : "";
      content += `<text x="${x}" y="${y+5+(j-(parts.length-1)/2)*18}" text-anchor="middle"${fit}>${esc(s)}</text>`;
    });
  });
  return svg(width+12, rows.length*102-16, content, lines.join(", "));
}
