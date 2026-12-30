// A closer way to place a diagram with groups or separate parts. Each part is
// laid out by itself, the parts are packed like words in lines of a chosen
// width, and the arrows between them find their way through the gaps.
import { folded, layered, type Box, type Link, type Placed, type Point } from "./layout";

const PAD = 16, HEAD = 34, GAP = 34, EDGE = 24, CELL = 6;
/** A placement whose size is known before its arrows are worked out. */
export interface Way { w: number; h: number; place: () => Placed | undefined }
interface Piece { nodes: number[]; links: number[]; p: Placed }
interface Part { w: number; h: number; group: number; pieces: { piece: Piece; x: number; y: number }[] }

/** Puts things side by side in lines no wider than room, each line centred. */
function shelves(sizes: { w: number; h: number }[], room: number, gap: number, middle: boolean) {
  const lines: { list: number[]; w: number; h: number }[] = [];
  sizes.forEach((s, i) => {
    const line = lines[lines.length - 1];
    if (line && line.w + gap + s.w <= room) { line.list.push(i); line.w += gap + s.w; line.h = Math.max(line.h, s.h); }
    else lines.push({ list: [i], w: s.w, h: s.h });
  });
  const w = Math.max(...lines.map((l) => l.w)), at: Point[] = [];
  let y = 0;
  for (const l of lines) {
    let x = (w - l.w) / 2;
    for (const i of l.list) { at[i] = [x, y + (middle ? (l.h - sizes[i].h) / 2 : 0)]; x += sizes[i].w + gap; }
    y += l.h + gap;
  }
  return { w, h: y - gap, at, lines };
}

export function packed(boxes: Box[], links: Link[], titles: number[], widths: number[], solid: boolean[]): Way[] {
  // What belongs together: boxes of one group, or loose ones that are joined.
  const root = boxes.map((_, i) => i);
  const find = (i: number): number => root[i] === i ? i : root[i] = find(root[i]);
  const inner = links.map((l) => boxes[l.from].group === boxes[l.to].group);
  links.forEach((l, i) => { if (inner[i]) root[find(l.from)] = find(l.to); });
  const joined = new Map<number, number[]>();
  boxes.forEach((_, i) => { const r = find(i); joined.set(r, [...joined.get(r) ?? [], i]); });
  const parts: { group: number; pieces: number[][] }[] = [], owner: number[] = [];
  for (const nodes of joined.values()) {
    const group = boxes[nodes[0]].group;
    let k = group < 0 ? -1 : parts.findIndex((q) => q.group === group);
    if (k < 0) k = parts.push({ group, pieces: [] }) - 1;
    parts[k].pieces.push(nodes);
    for (const i of nodes) owner[i] = k;
  }
  const outer = links.flatMap((_, i) => inner[i] ? [] : [i]);
  if (parts.length < 2 || outer.length > 30) return [];

  // The parts in the order the arrows lead through them.
  const order: number[] = [], left = new Set(parts.keys());
  while (left.size) {
    let next = -1, least = Infinity;
    for (const k of left) {
      const before = outer.filter((i) => owner[links[i].to] === k && left.has(owner[links[i].from])).length;
      if (before < least) { least = before; next = k; }
    }
    order.push(next); left.delete(next);
  }

  // Every way to draw each piece, to take the lowest that fits a width.
  const choices = parts.map((part) => part.pieces.map((nodes): Piece[] => {
    const own = links.flatMap((l, i) => inner[i] && nodes.includes(l.from) ? [i] : []);
    const some = nodes.map((i) => ({ ...boxes[i], group: -1 }));
    const local = own.map((i) => ({ ...links[i], from: nodes.indexOf(links[i].from), to: nodes.indexOf(links[i].to) }));
    const ways: (Placed | undefined)[] = [layered(some, local, [], false)];
    if (nodes.length > 1) ways.push(layered(some, local, [], true));
    if (nodes.length > 3) for (let k = 2; k < Math.min(nodes.length, 7); k++) ways.push(folded(some, local, k));
    return ways.flatMap((p) => p ? [{ nodes, links: own, p }] : []);
  }));
  const build = (k: number, room: number): Part => {
    const { group } = parts[k], framed = group >= 0, within = room - (framed ? PAD * 2 : 0);
    const pieces = choices[k].map((list) => {
      const fits = list.filter((c) => c.p.w <= within);
      return fits.length ? fits.reduce((a, b) => b.p.h < a.p.h ? b : a) : list.reduce((a, b) => b.p.w < a.p.w ? b : a);
    });
    const s = shelves(pieces.map((c) => c.p), within, 20, true);
    const w = framed ? Math.max(s.w + PAD * 2, titles[group] + 28) : s.w, x = (w - s.w) / 2;
    return { w, h: s.h + (framed ? HEAD + PAD : 0), group, pieces: pieces.map((piece, i) => ({ piece, x: x + s.at[i][0], y: s.at[i][1] + (framed ? HEAD : 0) })) };
  };

  const gap = Math.max(GAP, ...outer.map((i) => (links[i].label?.h ?? 0) + 22));
  const ways: Way[] = [], known = new Set<string>();
  for (const width of widths) for (const share of [1, 2, 3]) {
    const list = order.map((k) => build(k, (width - gap * (share - 1)) / share));
    const s = shelves(list, Math.max(width, ...list.map((q) => q.w)), gap, false);
    const key = Math.round(s.w) + "x" + Math.round(s.h);
    if (known.has(key)) continue;
    known.add(key);
    // Arrows may also go around the outside.
    const edge = outer.length ? EDGE : 0;
    ways.push({ w: s.w + edge * 2, h: s.h + edge * 2, place: () => put(list, s, edge) });
  }
  return ways;

  function put(list: Part[], s: ReturnType<typeof shelves>, edge: number): Placed | undefined {
    const out: Placed = { w: s.w + edge * 2, h: s.h + edge * 2, at: [], row: [], links: [], frames: titles.map(() => ({ x: 0, y: 0, w: 0, h: 0 })) };
    for (const line of s.lines) {
      // Frames in a line share the room that is left over and end together.
      const framed = line.list.filter((i) => list[i].group >= 0).length, spare = framed ? (s.w - line.w) / framed : 0;
      let x = framed ? 0 : (s.w - line.w) / 2;
      for (const i of line.list) {
        const q = list[i], more = q.group >= 0 ? spare : 0, y = s.at[i][1], down = (line.h - q.h) / 2;
        if (q.group >= 0) out.frames[q.group] = { x: x + edge, y: y + edge, w: q.w + more, h: line.h };
        for (const { piece, x: px, y: py } of q.pieces) {
          const dx = x + more / 2 + px + edge, dy = y + down + py + edge, move = ([a, b]: Point): Point => [a + dx, b + dy];
          piece.nodes.forEach((n, j) => { out.at[n] = move(piece.p.at[j]); out.row[n] = piece.p.row[j]; });
          piece.links.forEach((l, j) => { const k = piece.p.links[j]; out.links[l] = { ...k, points: k.points.map(move), label: k.label && move(k.label) }; });
        }
        x += q.w + more + gap;
      }
    }
    return route(out, boxes, links, outer, solid, titles) ? out : undefined;
  }
}

/** Finds a way for each of these arrows around the boxes and the words, on a
 *  grid of small squares. Turns, crossings and company cost extra. */
function route(p: Placed, boxes: Box[], links: Link[], which: number[], solid: boolean[], titles: number[]): boolean {
  const W = Math.ceil(p.w / CELL), H = Math.ceil(p.h / CELL), size = W * H;
  const shut = new Uint8Array(size), cost = new Uint8Array(size), used = [new Uint8Array(size), new Uint8Array(size)];
  const mid = (c: number) => (c + 0.5) * CELL;
  const over = (x: number, y: number, w: number, h: number, room: number, act: (c: number) => void) => {
    for (let r = Math.max(0, Math.ceil((y - h / 2 - room) / CELL - 0.5)); r < H && mid(r) <= y + h / 2 + room; r++) {
      for (let c = Math.max(0, Math.ceil((x - w / 2 - room) / CELL - 0.5)); c < W && mid(c) <= x + w / 2 + room; c++) act(r * W + c);
    }
  };
  boxes.forEach((b, i) => over(p.at[i][0], p.at[i][1], b.w, b.h, 5, (c) => { shut[c] = 1; }));
  const taken: { x: number; y: number; w: number; h: number }[] = boxes.map((b, i) => ({ x: p.at[i][0], y: p.at[i][1], w: b.w, h: b.h }));
  const word = (at: Point, l: { w: number; h: number }) => {
    taken.push({ x: at[0], y: at[1], w: l.w, h: l.h });
    over(at[0], at[1], l.w, l.h, 2, (c) => { shut[c] = 1; });
  };
  const wear = (points: Point[]) => {
    for (let i = 1; i < points.length; i++) {
      const [a, b] = [points[i - 1], points[i]], far = Math.max(1, Math.ceil(Math.hypot(b[0] - a[0], b[1] - a[1]) / CELL));
      for (let j = 0; j <= far; j++) {
        const c = Math.floor((a[0] + (b[0] - a[0]) * j / far) / CELL), r = Math.floor((a[1] + (b[1] - a[1]) * j / far) / CELL);
        if (c >= 0 && r >= 0 && c < W && r < H) used[Math.abs(b[0] - a[0]) > Math.abs(b[1] - a[1]) ? 0 : 1][r * W + c] = 1;
      }
    }
  };
  links.forEach((l, i) => { const k = p.links[i]; if (k) { wear(k.points); if (l.label && k.label) word(k.label, l.label); } });
  p.frames.forEach((f, g) => {
    if (!f.w) return;
    // Not along the edge of a frame, and not through its title.
    for (const [x, w] of [[f.x, 0], [f.x + f.w, 0]]) over(x, f.y + f.h / 2, w, f.h, 4, (c) => { cost[c] = 3; });
    for (const y of [f.y, f.y + f.h]) over(f.x + f.w / 2, y, f.w, 0, 4, (c) => { cost[c] = 3; });
    const title = { x: f.x + 14 + titles[g] / 2, y: f.y + 15, w: titles[g] + 10, h: 19 };
    taken.push(title);
    over(title.x, title.y, title.w, title.h, 2, (c) => { cost[c] = 12; });
  });

  // Where an arrow can leave or reach a box: right, down, left, up.
  const step: Point[] = [[1, 0], [0, 1], [-1, 0], [0, -1]], busy = new Map<string, number>();
  interface Port { cell: number; dir: number; cost: number; end: Point }
  const ports = (n: number): Port[] => {
    const [x, y] = p.at[n], b = boxes[n], found: Port[] = [];
    step.forEach(([dx, dy], dir) => {
      const half = (dx ? b.h : b.w) / 2, reach = (dx ? b.w : b.h) / 2, centre = dx ? y : x, out = dx ? x + dx * reach : y + dy * reach;
      const first = Math.floor(centre / CELL), most = solid[n] ? Math.max(0, Math.floor((half - 12) / CELL)) : 0, sign = dx + dy;
      for (let o = -most; o <= most; o++) {
        const lane = first + o, end: Point = dx ? [out, solid[n] ? mid(lane) : centre] : [solid[n] ? mid(lane) : centre, out];
        let cell = -1;
        // Room for the head of the arrow before the first turn.
        for (let far = 6; far < 22; far += CELL) {
          const a = Math.floor((out + sign * far) / CELL), c = dx ? a : lane, r = dx ? lane : a;
          if (c < 0 || r < 0 || c >= W || r >= H) { cell = -1; break; }
          cell = r * W + c;
          if (shut[cell] && far > 6) { cell = -1; break; }
        }
        if (cell >= 0) found.push({ cell, dir, end, cost: Math.abs(o) + 14 * (busy.get(n + "," + dir + "," + lane) ?? 0) });
      }
    });
    return found;
  };

  const best = new Int32Array(size * 4), from = new Int32Array(size * 4);
  const far = (i: number) => Math.hypot(p.at[links[i].from][0] - p.at[links[i].to][0], p.at[links[i].from][1] - p.at[links[i].to][1]);
  for (const i of [...which].sort((a, b) => far(a) - far(b))) {
    const { from: a, to: b, label } = links[i], outs = ports(a), ins = ports(b);
    best.fill(1 << 29); from.fill(-1);
    const queue: number[][] = [];
    const add = (state: number, total: number, before: number) => {
      if (total >= best[state]) return;
      best[state] = total; from[state] = before;
      (queue[total] ??= []).push(state);
    };
    for (const o of outs) add(o.cell * 4 + o.dir, o.cost, -1);
    const goals = new Map<number, Port>();
    for (const o of ins) goals.set(o.cell * 4 + (o.dir + 2) % 4, o);
    let done = -1, least = Infinity;
    for (let t = 0; t < queue.length && t < least; t++) for (const s of queue[t] ?? []) {
      if (best[s] !== t) continue;
      const goal = goals.get(s);
      if (goal && t + goal.cost < least) { least = t + goal.cost; done = s; }
      const c = s >> 2, dir = s & 3, x = c % W, y = (c - x) / W;
      for (let d = 0; d < 4; d++) {
        if (d === (dir + 2) % 4) continue;
        const u = x + step[d][0], v = y + step[d][1], k = v * W + u;
        if (u < 0 || v < 0 || u >= W || v >= H || shut[k]) continue;
        const beside = d % 2 ? (u ? used[1][k - 1] : 0) + (u < W - 1 ? used[1][k + 1] : 0) : (v ? used[0][k - W] : 0) + (v < H - 1 ? used[0][k + W] : 0);
        add(k * 4 + d, t + 1 + (d === dir ? 0 : 9) + cost[k] + used[d % 2][k] * 9 + used[1 - d % 2][k] * 4 + beside * 2, s);
      }
    }
    if (done < 0) return false;
    const goal = goals.get(done)!, cells: Point[] = [];
    let s = done;
    for (;; s = from[s]) { const c = s >> 2, x = c % W; cells.unshift([mid(x), mid((c - x) / W)]); if (from[s] < 0) break; }
    const start = outs.find((o) => o.cell * 4 + o.dir === s)!;
    for (const [n, o] of [[a, start], [b, goal]] as [number, Port][]) {
      const lane = o.dir % 2 ? o.cell % W : Math.floor(o.cell / W), key = n + "," + o.dir + ",";
      for (const l of [lane - 1, lane, lane + 1]) busy.set(key + l, (busy.get(key + l) ?? 0) + 1);
    }
    // Only the corners stay, with the ends moved onto the boxes.
    const line = [start.end, ...cells, goal.end];
    const flat = (q: Point, r: Point) => Math.abs(q[1] - r[1]) < Math.abs(q[0] - r[0]);
    const points = line.filter((q, j) => !j || j === line.length - 1 || flat(line[j - 1], q) !== flat(q, line[j + 1]));
    if (points.length > 2) {
      // The middle of a diamond's side is rarely the middle of a square.
      const l = points.length - 1;
      points[1] = start.dir % 2 ? [points[0][0], points[1][1]] : [points[1][0], points[0][1]];
      points[l - 1] = goal.dir % 2 ? [points[l][0], points[l - 1][1]] : [points[l - 1][0], points[l][1]];
    }
    let spot: Point | undefined;
    if (label) {
      let most = -Infinity;
      for (let j = 1; j < points.length; j++) {
        const [q, r] = [points[j - 1], points[j]], long = Math.hypot(r[0] - q[0], r[1] - q[1]);
        const side = flat(q, r), room = side ? label.w : label.h;
        // On the line, or right beside it where there is no room for that.
        for (const off of [0, -1, 1]) for (let k = 0; k <= 20; k++) {
          const x = q[0] + (r[0] - q[0]) * k / 20 + (side ? 0 : off * (label.w / 2 + 3)), y = q[1] + (r[1] - q[1]) * k / 20 + (side ? off * (label.h / 2 + 2) : 0);
          if (x - label.w / 2 < 0 || y - label.h / 2 < 0 || x + label.w / 2 > p.w || y + label.h / 2 > p.h) continue;
          if (taken.some((o) => Math.abs(o.x - x) < (o.w + label.w) / 2 + 2 && Math.abs(o.y - y) < (o.h + label.h) / 2 + 2)) continue;
          let hidden = 0;
          over(x, y, label.w, label.h, 0, (c) => { hidden += used[0][c] + used[1][c]; });
          const good = Math.min(0, long - room - 24) - Math.abs(k - 10) - hidden * 3 - (off ? 60 : 0);
          if (good > most) { most = good; spot = [x, y]; }
        }
      }
      if (!spot) return false;
      word(spot, label);
    }
    wear(points);
    p.links[i] = { points, label: spot, back: false, square: true };
  }
  return true;
}
