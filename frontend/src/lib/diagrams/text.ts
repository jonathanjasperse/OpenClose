// Text in diagrams. It is measured in the font it will be shown in and the
// shapes are made to fit it, so letters are never stretched or squeezed.
export const esc = (s: string) => s.replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;").replaceAll('"', "&quot;");

let pen: CanvasRenderingContext2D | null | undefined;
let family = "";

export function measure(text: string, size: number, weight: number): number {
  if (pen === undefined) {
    pen = typeof document === "undefined" ? null : document.createElement("canvas").getContext("2d");
    if (pen) family = getComputedStyle(document.body).fontFamily || "sans-serif";
  }
  if (pen) {
    pen.font = `${weight} ${size}px ${family}`;
    return pen.measureText(text).width;
  }
  // No page to measure on, as in the tests.
  let em = 0;
  for (const c of text) em += c > "\u2e7f" ? 1.05 : /[ilj.,:;'|!()[\] ]/.test(c) ? 0.3 : /[A-Zmw@%]/.test(c) ? 0.74 : 0.58;
  return em * size;
}

interface Line { text: string; size: number; weight: number; fill: string; y: number }
export interface Label { w: number; h: number; lines: Line[]; plain: string }

/** Breaks a line into as few as fit, of about the same length. */
export function wrap(text: string, max: number, size: number, weight: number): string[] {
  const words: string[] = [];
  for (const word of text.split(/\s+/).filter(Boolean)) {
    // A word too long for a line, such as a web address, breaks anywhere.
    let part = "";
    for (const c of measure(word, size, weight) > max * 1.4 ? word : "") {
      if (part && measure(part + c, size, weight) > max) { words.push(part); part = ""; }
      part += c;
    }
    words.push(part || word);
  }
  const fill = (width: number) => {
    const out: string[] = [];
    for (const word of words) {
      const longer = out.length ? out[out.length - 1] + " " + word : word;
      if (out.length && measure(longer, size, weight) <= width) out[out.length - 1] = longer;
      else out.push(word);
    }
    return out;
  };
  let best = fill(max);
  const count = best.length;
  for (let low = max / 3, high = max; high - low > 4;) {
    const mid = (low + high) / 2, lines = fill(mid);
    if (lines.length <= count) { best = lines; high = mid; } else low = mid;
  }
  return best;
}

/** Lays out a label. After a line break, the first line is a title and the
 *  rest is smaller text below it. */
export function label(text: string, max: number, size = 14, weight = 500, fill = "#fafafa"): Label {
  const parts = text.split("\n").map((s) => s.trim()).filter(Boolean);
  const lines: Line[] = [];
  let y = 0;
  parts.forEach((part, i) => {
    const small = i > 0, s = small ? size - 1.5 : size, w = parts.length > 1 ? (small ? 400 : 600) : weight;
    if (i === 1) y += 2;
    for (const line of wrap(part, max, s, w)) {
      y += Math.round(s * 1.35);
      lines.push({ text: line, size: s, weight: w, fill: small ? "#b9bfc7" : fill, y: y - s * 0.36 });
    }
  });
  return { w: Math.ceil(Math.max(0, ...lines.map((l) => measure(l.text, l.size, l.weight)))), h: y, lines, plain: parts.join(", ") };
}

/** Draws a label with its middle at x, y. */
export const write = (l: Label, x: number, y: number, anchor = "middle") => l.lines.map((t) =>
  `<text x="${round(x)}" y="${round(y - l.h / 2 + t.y)}" text-anchor="${anchor}" font-size="${t.size}" font-weight="${t.weight}" fill="${t.fill}">${esc(t.text)}</text>`).join("");

export const round = (n: number) => Math.round(n * 10) / 10;
