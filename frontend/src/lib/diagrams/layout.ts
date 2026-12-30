// Places the boxes of a diagram in rows, so that arrows run one way, cross
// each other as little as possible and never pass through a box.
export interface Box { w: number; h: number; group: number }
export interface Link { from: number; to: number; tail?: boolean; label?: { w: number; h: number } }
export type Point = [number, number];
export interface Placed {
  w: number; h: number;
  at: Point[];                     // the middle of each box
  row: number[];                   // the step each box belongs to
  links: { points: Point[]; label?: Point; back: boolean; square?: boolean }[]; // square ones turn corners
  frames: { x: number; y: number; w: number; h: number }[]; // around groups
}

/** Something in a row: a box, or the place where a long arrow passes it. */
interface Cell { along: number; side: number; row: number; group: number; box: boolean; up: number[]; down: number[] }

const mean = (list: number[]) => list.reduce((a, b) => a + b, 0) / list.length;

/** Rows run downwards, or to the right when across is set. "Along" is the
 *  way the arrows run and "side" is the other one. */
export function layered(boxes: Box[], links: Link[], titles: number[], across: boolean): Placed {
  const n = boxes.length;
  // Arrows that lead back to an earlier step are turned around for now.
  const back = links.map(() => false), next: number[][] = boxes.map(() => []);
  links.forEach((l, i) => next[l.from].push(i));
  const seen = new Uint8Array(n), order: number[] = [];
  const visit = (v: number) => {
    seen[v] = 1;
    for (const i of next[v]) {
      if (seen[links[i].to] === 1) back[i] = true;
      else if (!seen[links[i].to]) visit(links[i].to);
    }
    seen[v] = 2; order.unshift(v);
  };
  const heads = boxes.map((_, v) => v).filter((v) => !links.some((l) => l.to === v));
  for (const v of [...heads, ...boxes.keys()]) if (!seen[v]) visit(v);
  const ends = links.map((l, i) => back[i] ? [l.to, l.from] : [l.from, l.to]);

  // Each box goes one row after the last one that leads to it. Rows between
  // hold the labels of arrows, so those get room like everything else.
  const row = new Array<number>(n).fill(0), step = links.some((l) => l.label) ? 2 : 1;
  for (const v of order) for (const [a, b] of ends) if (a === v) row[b] = Math.max(row[b], row[v] + 1);
  for (const v of heads) {
    const after = ends.filter(([a]) => a === v).map(([, b]) => row[b]);
    if (after.length) row[v] = Math.min(...after) - 1;
  }
  const cells: Cell[] = boxes.map((b, i) => ({
    along: across ? b.w : b.h, side: across ? b.h : b.w, row: row[i] * step, group: b.group, box: true, up: [], down: [],
  }));
  const paths = ends.map(([a, b], i) => {
    const path = [a], { label } = links[i], group = boxes[a].group === boxes[b].group ? boxes[a].group : -1;
    const spot = back[i] ? cells[b].row - 1 : cells[a].row + 1;
    for (let r = cells[a].row + 1; r < cells[b].row; r++) {
      const l = r === spot ? label : undefined;
      cells.push({ along: l ? (across ? l.w : l.h) : 0, side: l ? (across ? l.h : l.w) : 2, row: r, group, box: false, up: [], down: [] });
      path.push(cells.length - 1);
    }
    path.push(b);
    for (let j = 1; j < path.length; j++) { cells[path[j - 1]].down.push(path[j]); cells[path[j]].up.push(path[j - 1]); }
    return path;
  });

  const rows: number[][] = Array.from({ length: Math.max(...cells.map((c) => c.row)) + 1 }, () => []);
  cells.forEach((c, i) => rows[c.row].push(i));
  const gap = (a: number, b: number) => {
    const p = cells[a], q = cells[b];
    return (p.side + q.side) / 2 + (p.box && q.box ? (across ? 18 : 26) : 16) + (p.group !== q.group ? 24 : 0);
  };
  const groups = titles.map((_, g) => cells.flatMap((c, i) => c.group === g ? [i] : []));

  // Go up and down the rows a few times, moving everything towards what it
  // is joined to, and keep the order with the fewest crossings.
  let x = cells.map(() => 0);
  const pack = (list: number[], want: number[]) => {
    list.forEach((i, j) => { x[i] = j ? Math.max(want[i], x[list[j - 1]] + gap(list[j - 1], i)) : want[i]; });
    const shift = list.length ? mean(list.map((i) => want[i] - x[i])) : 0;
    for (const i of list) x[i] += shift;
  };
  for (const list of rows) pack(list, x);
  const middle = () => groups.map((g) => g.length ? mean(g.map((i) => x[i])) : 0);
  const sorted = (list: number[], want: number[], mid: number[]) => list.map((i, j) => ({ i, j })).sort((a, b) => {
    const p = cells[a.i].group, q = cells[b.i].group;
    if (p === q) return want[a.i] - want[b.i] || a.j - b.j;
    return (p < 0 ? want[a.i] : mid[p]) - (q < 0 ? want[b.i] : mid[q]) || p - q || a.j - b.j;
  }).map((o) => o.i);
  const crossings = () => {
    let count = 0;
    for (const list of rows) {
      const lines = list.flatMap((i, p) => cells[i].down.map((d) => [p, x[d]]));
      for (let i = 0; i < lines.length; i++) for (let j = i + 1; j < lines.length; j++) {
        if ((lines[i][0] - lines[j][0]) * (lines[i][1] - lines[j][1]) < 0) count++;
      }
    }
    return count;
  };
  let fewest = Infinity, best = { rows: rows.map((r) => [...r]), x };
  for (let turn = 0; turn < 14 && fewest; turn++) {
    const down = turn % 2 === 0;
    for (const r of down ? rows.keys() : [...rows.keys()].reverse()) {
      const want = [...x];
      for (const i of rows[r]) {
        const near = down ? cells[i].up : cells[i].down;
        if (near.length) want[i] = mean(near.map((k) => x[k]));
      }
      rows[r] = sorted(rows[r], want, middle());
      pack(rows[r], want);
    }
    const count = crossings();
    if (count < fewest) { fewest = count; best = { rows: rows.map((r) => [...r]), x: [...x] }; }
  }
  x = best.x;
  const mid = middle();
  best.rows.forEach((list, r) => { rows[r] = sorted(list, x, mid); });

  // Now the exact places. Everything pulls towards its neighbours while these
  // rules push things apart: [a, b, by] keeps b at least that far after a.
  // Every group has a start and an end of its own that nothing else may enter.
  const rules: [number, number, number][] = [];
  for (const list of rows) for (let j = 1; j < list.length; j++) rules.push([list[j - 1], list[j], gap(list[j - 1], list[j])]);
  const pad = across ? 14 : 16, head = 26;
  const from = (g: number) => cells.length + g * 2, to = (g: number) => cells.length + g * 2 + 1;
  const tight = () => groups.forEach((g, k) => {
    if (!g.length) return;
    x[from(k)] = Math.min(...g.map((i) => x[i] - cells[i].side / 2)) - pad - (across ? head - 8 : 0);
    x[to(k)] = Math.max(...g.map((i) => x[i] + cells[i].side / 2)) + pad;
  });
  tight();
  const span = groups.map((g) => [Math.min(...g.map((i) => cells[i].row)), Math.max(...g.map((i) => cells[i].row))]);
  groups.forEach((g, k) => {
    if (!g.length) return;
    for (const i of g) {
      rules.push([from(k), i, cells[i].side / 2 + pad + (across ? head - 8 : 0)], [i, to(k), cells[i].side / 2 + pad]);
    }
    if (!across) rules.push([from(k), to(k), titles[k] + 28]);
    for (let r = span[k][0]; r <= span[k][1]; r++) {
      const inside = rows[r].findIndex((i) => cells[i].group === k);
      rows[r].forEach((i, j) => {
        if (cells[i].group >= 0 || !cells[i].box) return;
        const before = inside < 0 ? x[i] < mid[k] : j < inside;
        rules.push(before ? [i, from(k), cells[i].side / 2 + 16] : [to(k), i, cells[i].side / 2 + 16]);
      });
    }
    groups.forEach((o, m) => {
      if (m === k || !o.length || span[k][0] > span[m][1] || span[m][0] > span[k][1]) return;
      if (mid[k] < mid[m] || (mid[k] === mid[m] && k < m)) rules.push([to(k), from(m), 18]);
    });
  });
  for (let turn = 0; turn < 360; turn++) {
    if (turn < 280) {
      // Both ends of an arrow are pulled equally, or everything would drift.
      const was = [...x];
      for (const path of paths) {
        for (let j = 1; j < path.length; j++) {
          const a = path[j - 1], b = path[j], busy = Math.max(cells[a].up.length + cells[a].down.length, cells[b].up.length + cells[b].down.length);
          const by = (was[b] - was[a]) * (path.length > step + 1 ? 0.3 : 0.9) / Math.max(2, busy);
          x[a] += by; x[b] -= by;
        }
        // A long arrow keeps to one line instead of weaving between the rows.
        const way = path.slice(1, -1), line = way.length > 1 ? mean(way.map((k) => x[k])) : 0;
        if (way.length > 1) for (const k of way) x[k] += (line - x[k]) * 0.8;
      }
      tight();
    }
    for (const [a, b, by] of rules) {
      const short = by - (x[b] - x[a]);
      if (short > 0) { x[a] -= short / 2; x[b] += short / 2; }
    }
  }
  // Whatever is still too close moves on until every rule holds. They all
  // point the same way, so this comes to an end.
  for (let turn = 0, moved = true; moved && turn < 500; turn++) {
    moved = false;
    for (const [a, b, by] of rules) if (by - (x[b] - x[a]) > 0.5) { x[b] = x[a] + by; moved = true; }
  }

  // The rows themselves, with room for the frames and titles of groups, and
  // for arrows to bend before their heads.
  const pointed = new Set(paths.flatMap((path, i) => back[i] || links[i].tail ? [cells[path[0]].row] : []));
  const start: number[] = [], end: number[] = [];
  let y = 0;
  rows.forEach((list, r) => {
    const opens = span.some((s, g) => groups[g].length && s[0] === r), closed = span.some((s, g) => groups[g].length && s[1] === r - 1);
    if (r) y += step === 1 ? (across ? 46 : 38) : r % 2 && !pointed.has(r - 1) ? 14 : 26;
    y += (opens ? (across ? pad : head + 10) : 0) + (closed ? pad : 0);
    start[r] = y;
    y += Math.max(0, ...list.map((i) => cells[i].along));
    end[r] = y;
  });
  if (span.some((s, g) => groups[g].length && s[1] === rows.length - 1)) y += pad;
  const edge = [...cells.flatMap((c, i) => [x[i] - c.side / 2, x[i] + c.side / 2]), ...x.slice(cells.length).filter((v) => v !== undefined)];
  const least = Math.min(...edge), wide = Math.max(...edge) - least;
  const turnRound = (side: number, along: number): Point => across ? [along, side - least] : [side - least, along];
  const centre = (i: number) => (start[cells[i].row] + end[cells[i].row]) / 2;

  return {
    w: across ? y : wide, h: across ? wide : y,
    at: boxes.map((_, i) => turnRound(x[i], centre(i))), row,
    links: paths.map((path, i) => {
      // A return arrow leaves room for the one going the other way.
      const off = (c: number) => back[i] ? Math.min(20, cells[c].side / 4) * (x[path[1]] < x[c] - 1 ? -1 : 1) : 0;
      const points: Point[] = [];
      let label: Point | undefined;
      path.forEach((c, j) => {
        const { row: r, box } = cells[c], side = x[c] + (box ? off(c) : 0);
        if (!box && links[i].label && cells[c].along) label = turnRound(side, centre(c));
        if (j) points.push(turnRound(side, start[r]));
        if (box) points.push(turnRound(side, centre(c)));
        if (j < path.length - 1) points.push(turnRound(side, end[r]));
      });
      return { points: back[i] ? points.reverse() : points, label, back: back[i] };
    }),
    frames: groups.map((g, k) => {
      if (!g.length) return { x: 0, y: 0, w: 0, h: 0 };
      const a = start[span[k][0]] - (across ? pad : head + 8), b = end[span[k][1]] + pad;
      const [px, py] = turnRound(x[from(k)], a), [qx, qy] = turnRound(x[to(k)], b);
      return { x: px, y: py, w: qx - px, h: qy - py };
    }),
  };
}

/** One long chain of steps, folded into rows that turn around at the ends. */
export function folded(boxes: Box[], links: Link[], perRow: number): Placed | undefined {
  const n = boxes.length;
  const chain = [links.find((l) => !links.some((o) => o.to === l.from))?.from ?? -1];
  while (chain.length <= n) {
    const out = links.filter((l) => l.from === chain[chain.length - 1]);
    if (!out.length) break;
    if (out.length > 1) return;
    chain.push(out[0].to);
  }
  if (chain[0] < 0 || chain.length !== n || links.length !== n - 1) return;
  const col = (j: number) => { const r = Math.floor(j / perRow), c = j % perRow; return r % 2 ? perRow - 1 - c : c; };
  const widths = Array.from({ length: perRow }, (_, c) => Math.max(...chain.filter((_, j) => col(j) === c).map((i) => boxes[i].w)));
  const link = (j: number) => links.find((l) => l.from === chain[j])!;
  const between = Array.from({ length: perRow - 1 }, (_, c) => Math.max(40, ...chain.slice(0, -1).flatMap((_, j) =>
    col(j) !== col(j + 1) && Math.min(col(j), col(j + 1)) === c ? [(link(j).label?.w ?? 0) + 36] : [])));
  const x = widths.map((w, c) => widths.slice(0, c).reduce((a, b) => a + b, 0) + between.slice(0, c).reduce((a, b) => a + b, 0) + w / 2);
  const heights = Array.from({ length: Math.ceil(n / perRow) }, (_, r) => Math.max(...chain.slice(r * perRow, (r + 1) * perRow).map((i) => boxes[i].h)));
  const down = links.some((l) => l.label) ? 56 : 40;
  const y = heights.map((h, r) => heights.slice(0, r).reduce((a, b) => a + b, 0) + r * down + h / 2);
  const at: Point[] = [], row: number[] = [];
  chain.forEach((i, j) => { at[i] = [x[col(j)], y[Math.floor(j / perRow)]]; row[i] = j; });
  return {
    w: x[perRow - 1] + widths[perRow - 1] / 2, h: y[y.length - 1] + heights[heights.length - 1] / 2, at, row, frames: [],
    links: links.map((l) => {
      const a = at[l.from], b = at[l.to];
      // Halfway between the edges of the boxes, not between their middles.
      const side = Math.sign(b[0] - a[0]);
      return { points: [a, b], back: false, label: l.label && (side
        ? [(a[0] + side * boxes[l.from].w / 2 + b[0] - side * boxes[l.to].w / 2) / 2, a[1]]
        : [a[0], (a[1] + boxes[l.from].h / 2 + b[1] - boxes[l.to].h / 2) / 2]) };
    }),
  };
}

/** A mind map: the first box in the middle, or on the left when it has only
 *  one side, and everything that belongs to it branching off sideways. */
export function tree(boxes: Box[], links: Link[], sides: 1 | 2): Placed {
  const inner = boxes.map((_, i) => links.filter((l) => l.from === i).map((l) => l.to));
  const row = boxes.map(() => 0), side = boxes.map(() => 1), at = boxes.map((): Point => [0, 0]);
  const gap = (i: number) => (i ? 9 : 20);
  const tall: number[] = [];
  const grow = (i: number): number => tall[i] = Math.max(boxes[i].h, inner[i].reduce((sum, c) => sum + grow(c), 0) + gap(i) * Math.max(0, inner[i].length - 1));
  grow(0);
  // The first half goes on the right and the rest on the left.
  const all = inner[0].reduce((sum, c) => sum + tall[c], 0);
  let used = 0;
  for (const c of inner[0]) { side[c] = sides === 1 || !used || used + tall[c] / 2 <= all / 2 ? 1 : -1; used += tall[c]; }
  const spread = (i: number, y: number, list: number[]) => {
    y -= (list.reduce((sum, c) => sum + tall[c], 0) + gap(i) * (list.length - 1)) / 2;
    for (const c of list) {
      row[c] = row[i] + 1;
      if (i) side[c] = side[i];
      at[c][1] = y + tall[c] / 2;
      spread(c, at[c][1], inner[c]);
      y += tall[c] + gap(i);
    }
  };
  for (const s of [1, -1]) spread(0, 0, inner[0].filter((c) => side[c] === s));
  // Boxes the same number of steps away start on one line.
  const edges = (s: number) => {
    const out = [boxes[0].w / 2];
    for (let r = 1; r <= Math.max(...row); r++) out.push(out[r - 1] + 34 + Math.max(0, ...boxes.filter((_, i) => row[i] === r && side[i] === s).map((b) => b.w)));
    return out;
  };
  const ends = { 1: edges(1), [-1]: edges(-1) } as Record<number, number[]>;
  boxes.forEach((b, i) => { if (i) at[i][0] = side[i] * (ends[side[i]][row[i] - 1] + 34 + b.w / 2); });
  const left = Math.min(...at.map((p, i) => p[0] - boxes[i].w / 2)), top = Math.min(...at.map((p, i) => p[1] - boxes[i].h / 2));
  for (const p of at) { p[0] -= left; p[1] -= top; }
  const middle = at[0][0];
  return {
    w: Math.max(...at.map((p, i) => p[0] + boxes[i].w / 2)), h: Math.max(...at.map((p, i) => p[1] + boxes[i].h / 2)), at, row, frames: [],
    links: links.map(({ from, to }) => {
      const s = side[to], out = middle + s * ends[s][row[from]];
      return { points: [at[from], [out, at[from][1]], [out + s * 34, at[to][1]], at[to]], back: false };
    }),
  };
}
