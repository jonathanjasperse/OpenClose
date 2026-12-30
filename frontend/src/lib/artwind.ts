// The wind in the OpenClose text art. The letters are a treetop in autumn:
// gusts of light cross them and change their characters from grey to
// white, leaves break off and settle on the ground below, and faint stars
// twinkle behind. This file decides what stands in each place; Home.tsx has
// it drawn by drawWind.

import { isLight, onTheme } from "./theme";

/** Rows of open sky above the letters, and of air and ground below them. */
export const SKY = 4, AIR = 5, GROUND = 3;
/** Columns of night on either side. */
export const SIDE = 4;
/** How many shades SHADES has. The last is the brightest. */
export const LEVELS = 24;

/** Characters from faint to dense, in groups that are about as dark as each
 *  other, so a place can change its character without changing its weight. */
const RAMP = ["-~", "=-", "+=i", "cvr", "xsvc", "oaes", "eYau", "VYX0", "X08%", "%8#"];
const DENSITY: Record<string, number> = { "-": 0.12, "=": 0.3, "+": 0.46, "*": 0.62, "#": 0.8, "%": 0.95 };

export interface Mark { x: number; y: number; char: string; level: number }
interface Leaf { x: number; y: number; speed: number; sway: number; phase: number; free: boolean }

const clamp = (v: number, low = 0, high = 1) => Math.max(low, Math.min(high, v));
/** A number from 0 to 1 that is always the same for a place. */
const fixed = (x: number, y: number, z = 0) => {
  let h = Math.imul(x + 101, 374761393) ^ Math.imul(y + 57, 668265263) ^ Math.imul(z + 13, 2147483647);
  h = Math.imul(h ^ (h >>> 13), 1274126177);
  return ((h ^ (h >>> 16)) >>> 0) / 4294967296;
};
/** Smooth noise: neighbouring places have nearly the same value. */
function noise(x: number, y: number): number {
  const x0 = Math.floor(x), y0 = Math.floor(y), u = x - x0, v = y - y0;
  const s = u * u * (3 - 2 * u), t = v * v * (3 - 2 * v);
  const top = fixed(x0, y0) * (1 - s) + fixed(x0 + 1, y0) * s;
  const low = fixed(x0, y0 + 1) * (1 - s) + fixed(x0 + 1, y0 + 1) * s;
  return top * (1 - t) + low * t;
}

export class Wind {
  readonly cols: number;
  readonly rows: number;
  /** Where the letters' strokes are, and how dense: 0 for nothing. */
  readonly ink: Float32Array;
  private cells: { x: number; y: number; d: number }[] = [];
  private stars: { x: number; y: number; rate: number; phase: number; char: string }[] = [];
  /** Places on the letters' lower edges, where leaves come off. */
  private edges: { x: number; y: number; open: boolean }[] = [];
  private leaves: Leaf[] = [];
  /** How freshly a leaf has landed in each column of the ground. */
  private landed: Float32Array;
  private last = 0;
  private due = 0;

  constructor(art: string, private random: () => number = Math.random) {
    const lines = art.split("\n");
    this.cols = Math.max(...lines.map((l) => l.length)) + SIDE * 2;
    this.rows = lines.length + SKY + AIR + GROUND;
    this.ink = new Float32Array(this.cols * this.rows);
    this.landed = new Float32Array(this.cols);
    lines.forEach((line, j) => [...line].forEach((c, i) => {
      if (c === " ") return;
      const x = i + SIDE, y = j + SKY, d = DENSITY[c] ?? 0.5;
      this.ink[y * this.cols + x] = d;
      this.cells.push({ x, y, d });
    }));
    for (const { x, y } of this.cells) {
      if (this.ink[(y + 1) * this.cols + x]) continue;
      let open = true;
      for (let k = y + 1; k < SKY + lines.length; k++) if (this.ink[k * this.cols + x]) open = false;
      this.edges.push({ x, y, open });
    }
    for (let y = 0; y < this.rows - GROUND; y++) for (let x = 0; x < this.cols; x++) {
      if (this.ink[y * this.cols + x] || fixed(x, y, 5) > 0.028) continue;
      const n = fixed(x, y, 6);
      this.stars.push({ x, y, rate: 0.5 + n * 1.6, phase: n * 40, char: n > 0.86 ? "*" : n > 0.66 ? "+" : "." });
    }
  }

  /** How strongly the wind lights a place, from 0 to 1. */
  gust(x: number, y: number, t: number): number {
    const roll = noise(x * 0.045 - t * 0.85, y * 0.16 + t * 0.22);
    const ripple = noise(x * 0.13 - t * 1.9 + 40, y * 0.34 - t * 0.3);
    return clamp((roll * 0.72 + ripple * 0.28 - 0.4) * 2.3);
  }

  /** Everything to draw at t seconds, letters first. */
  frame(t: number): { marks: Mark[]; glows: { x: number; y: number; strength: number }[] } {
    const dt = clamp(t - this.last, 0, 0.2);
    this.last = t;
    const marks: Mark[] = [], glows: { x: number; y: number; strength: number }[] = [];
    const letters = this.rows - SKY - AIR - GROUND;

    for (const { x, y, d } of this.cells) {
      const g = this.gust(x, y, t);
      const low = (y - SKY) / letters; // the lower leaves are darker, as in shade
      const light = clamp(0.3 + d * 0.34 - low * 0.13 + g * (0.3 + d * 0.3) + (fixed(x, y, 2) - 0.5) * 0.1);
      // A place turns to another character now and then, sooner in a gust.
      const turn = Math.floor(t * (0.7 + g * 2.6) + fixed(x, y, 3) * 9);
      const group = RAMP[Math.min(RAMP.length - 1, Math.floor(clamp(d * 0.72 + g * 0.3) * RAMP.length))];
      marks.push({ x, y, char: group[Math.floor(fixed(x, y, turn) * group.length)], level: Math.round(light * (LEVELS - 1)) });
      if (g > 0.5 && x % 3 === 0 && y % 2 === 0) glows.push({ x, y, strength: (g - 0.5) * 1.5 * d });
    }

    for (const s of this.stars) {
      const b = 0.5 + 0.5 * Math.sin(t * s.rate + s.phase);
      marks.push({ x: s.x, y: s.y, char: s.char, level: -1 - Math.round(b * 5) });
    }

    // Leaves come off where the wind is strong.
    this.due -= dt;
    if (this.due <= 0 && this.leaves.length < 90 && this.edges.length) {
      this.due = 0.01 + this.random() * 0.05;
      const e = this.edges[Math.floor(this.random() * this.edges.length)];
      if ((e.open || this.random() < 0.3) && this.gust(e.x, e.y, t) + 0.4 > this.random()) {
        this.leaves.push({ x: e.x, y: e.y + 0.6, speed: 1.7 + this.random() * 2.1, sway: 0.5 + this.random() * 1.6, phase: this.random() * 7, free: false });
      }
    }
    const floor = this.rows - GROUND;
    this.leaves = this.leaves.filter((l) => {
      l.y += l.speed * dt;
      l.x += (0.9 + this.gust(l.x, l.y, t) * 3.2 + Math.cos(t * 2.1 + l.phase) * l.sway) * dt;
      const x = Math.round(l.x), y = Math.round(l.y);
      if (x < 0 || x >= this.cols) return false;
      if (y >= floor) { this.landed[x] = 1; return false; }
      const inside = this.ink[y * this.cols + x] > 0;
      if (inside) return !l.free; // it lands on a letter below, or hasn't left its own yet
      l.free = true;
      const turn = Math.floor(t * 2.5 + l.phase);
      marks.push({ x, y, char: "aevxYocs*"[Math.floor(fixed(x, turn, 7) * 9)], level: 14 + Math.floor(fixed(turn, Math.floor(l.phase * 9), 8) * 9) });
      return true;
    });

    // The ground is what fell before, thinning out downwards. A new leaf is
    // bright for a few seconds.
    for (let x = 0; x < this.cols; x++) {
      this.landed[x] = Math.max(0, this.landed[x] - dt * 0.4);
      const edge = clamp(Math.min(x, this.cols - 1 - x) / 22);
      for (let k = 0; k < GROUND; k++) {
        const y = floor + k;
        const thick = (0.45 + 0.55 * noise(x * 0.07 + 9, k * 0.8)) * edge * [0.72, 0.9, 0.42][k];
        const fresh = k === 0 ? this.landed[x] : 0;
        if (fixed(x, y, 4) > thick && !fresh) continue;
        const g = this.gust(x, y, t);
        const turn = Math.floor(t * 0.35 + fixed(x, y, 3) * 9);
        marks.push({ x, y, char: "~-/xvcaoesrY"[Math.floor(fixed(x, y, turn + 20) * 12)], level: Math.min(20, Math.round(2 + g * 5 + fixed(x, y, 9) * 3 + fresh * 12)) });
      }
    }
    return { marks, glows };
  }
}

/** The greys, from the shade to the light: how far along, and how bright. In
 *  the light look the tree stands against the day, so they are the other way
 *  round: a gust turns the letters from grey to black. */
const STOPS: [number, number][] = [
  [0, 46], [0.18, 78], [0.36, 119], [0.55, 172], [0.74, 216], [0.9, 243], [1, 255],
];
export function shade(level: number, day = false): string {
  if (level < 0) { // a star, from its faintest to its brightest
    const n = 40 + (-1 - level) * 26, v = day ? 255 - Math.round(n * 0.8) : n;
    return `rgb(${v},${v},${v})`;
  }
  const p = clamp(level / (LEVELS - 1));
  const i = Math.max(1, STOPS.findIndex((s) => s[0] >= p)), a = STOPS[i - 1], b = STOPS[i];
  const k = (p - a[0]) / (b[0] - a[0]);
  const n = Math.round(a[1] + (b[1] - a[1]) * k), v = day ? 255 - Math.round(n * 0.92) : n;
  return `rgb(${v},${v},${v})`;
}

const FPS = 24;

/** Draws the wind into a canvas that lies over the letters, until the function
 *  it gives is called. Sizes come from the letters' own text, so it follows
 *  the window. It draws nothing while the window is hidden. */
export function drawWind(canvas: HTMLCanvasElement, letters: HTMLElement, art: string): () => void {
  const wind = new Wind(art);
  const g = canvas.getContext("2d")!;
  const still = window.matchMedia("(prefers-reduced-motion: reduce)");
  let cw = 0, ch = 0, ratio = 0, sheet = new Map<string, HTMLCanvasElement>(), glow: HTMLCanvasElement;
  let wake = 0, last = 0;

  // Each character is drawn once per shade and then copied, which is much
  // quicker than writing text.
  const tile = (char: string, level: number) => {
    const key = char + level;
    let c = sheet.get(key);
    if (!c) {
      c = document.createElement("canvas");
      c.width = Math.ceil(cw * 1.5);
      c.height = Math.ceil(ch * 1.2);
      const k = c.getContext("2d")!, style = getComputedStyle(letters);
      k.font = `700 ${parseFloat(style.fontSize) * ratio}px ${style.fontFamily}`;
      k.textAlign = "center";
      k.textBaseline = "middle";
      k.fillStyle = shade(level, isLight());
      k.fillText(char, c.width / 2, c.height / 2);
      sheet.set(key, c);
    }
    return c;
  };
  const measure = () => {
    const box = letters.getBoundingClientRect(), lines = art.split("\n");
    if (!box.width) return;
    ratio = window.devicePixelRatio || 1;
    cw = (box.width / (wind.cols - SIDE * 2)) * ratio;
    ch = (box.height / lines.length) * ratio;
    canvas.width = Math.round(cw * wind.cols);
    canvas.height = Math.round(ch * wind.rows);
    Object.assign(canvas.style, {
      width: `${canvas.width / ratio}px`, height: `${canvas.height / ratio}px`,
      left: `${(-cw * SIDE) / ratio}px`, top: `${(-ch * SKY) / ratio}px`,
    });
    sheet = new Map();
    glow = document.createElement("canvas");
    glow.width = glow.height = Math.ceil(ch * 7);
    const k = glow.getContext("2d")!, r = glow.width / 2, light = k.createRadialGradient(r, r, 0, r, r, r);
    const day = isLight(), grey = (v: number, a: number) => `rgba(${day ? "0,0,0" : `${v},${v},${v}`},${day ? a / 3 : a})`;
    light.addColorStop(0, grey(228, 0.26));
    light.addColorStop(0.45, grey(213, 0.09));
    light.addColorStop(1, grey(209, 0));
    k.fillStyle = light;
    k.fillRect(0, 0, glow.width, glow.height);
    draw(last || 3000);
  };
  const draw = (now: number) => {
    if (!cw) return;
    last = now;
    const { marks, glows } = wind.frame(now / 1000);
    g.globalCompositeOperation = "source-over";
    g.globalAlpha = 1;
    g.clearRect(0, 0, canvas.width, canvas.height);
    for (const m of marks) {
      const c = tile(m.char, m.level);
      g.drawImage(c, Math.round((m.x + 0.5) * cw - c.width / 2), Math.round((m.y + 0.5) * ch - c.height / 2));
    }
    if (!isLight()) g.globalCompositeOperation = "lighter";
    for (const s of glows) {
      g.globalAlpha = clamp(s.strength);
      g.drawImage(glow, (s.x + 0.5) * cw - glow.width / 2, (s.y + 0.5) * ch - glow.height / 2);
    }
  };
  const tick = (now: number) => {
    wake = requestAnimationFrame(tick);
    if (!still.matches && now - last >= 1000 / FPS - 4) draw(now);
  };
  const sizes = new ResizeObserver(measure);
  sizes.observe(letters);
  const dressed = onTheme(measure);
  void document.fonts.ready.then(measure);
  wake = requestAnimationFrame(tick);
  return () => { cancelAnimationFrame(wake); sizes.disconnect(); dressed(); };
}
