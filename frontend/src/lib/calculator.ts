// A ```calculator block in a reply is a small calculator the reader can use.
// Each line is a box to fill in, with a slider if it has a range, a choice or a
// result:
//
//   Fuel for a trip
//   km | Distance | 300 | 0 to 2000 | km
//   way | Trip | One way | One way=1, Round trip=2
//   total | Fuel cost | km * way * 0.12 | $
//   note | Leaves out tolls.
//
// The formulas come from a model, so they are never run as code: the parser
// below knows numbers, names and a fixed list of functions, and nothing else.

const esc = (s: string) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");

type Get = (name: string) => number;
type Sum = (get: Get) => number;

const functions: Record<string, (...n: number[]) => number> = {
  min: Math.min, max: Math.max, abs: Math.abs, sqrt: Math.sqrt, exp: Math.exp, pow: Math.pow, floor: Math.floor, ceil: Math.ceil,
  round: (x, places = 0) => { const by = 10 ** places; return Math.round(x * by) / by; },
  ln: Math.log, log2: Math.log2, log10: Math.log10, log: (x, base = 10) => base === 10 ? Math.log10(x) : Math.log(x) / Math.log(base),
  sin: Math.sin, cos: Math.cos, tan: Math.tan,
  if: (test, yes, no = 0) => test ? yes : no,
};
const constants: Record<string, number> = { pi: Math.PI, e: Math.E };

/** Reads a formula, and gives undefined for one it doesn't understand. Names
 *  it uses are added to `uses`. */
export function formula(text: string, uses = new Set<string>()): Sum | undefined {
  const source = text.replace(/^\s*(?:[a-z_]\w*\s*)?=(?!=)/i, "").replace(/\[/g, "(").replace(/\]/g, ")").replace(/\bMath\./g, "").replace(/\*\*/g, "^").replace(/[×·]/g, "*").replace(/÷/g, "/").replace(/−/g, "-")
    .replace(/≤/g, "<=").replace(/≥/g, ">=").toLowerCase();
  const parts = source.match(/\d+(?:\.\d+)?(?:e[+-]?\d+)?|\.\d+|[a-z_]\w*|<=|>=|==|!=|<>|\S/g) ?? [];
  if (!parts.length || parts.length > 400) return undefined;
  let at = 0;
  const take = (...any: string[]) => any.includes(parts[at]) ? parts[at++] : undefined;
  const need = (one: string) => { if (!take(one)) throw 0; };
  const chain = (next: () => Sum, signs: Record<string, (a: number, b: number) => number>) => {
    let left = next();
    for (let sign; (sign = take(...Object.keys(signs)));) {
      const a = left, b = next(), work = signs[sign];
      left = (get) => work(a(get), b(get));
    }
    return left;
  };
  const compare = (): Sum => chain(add, {
    "<": (a, b) => +(a < b), ">": (a, b) => +(a > b), "<=": (a, b) => +(a <= b), ">=": (a, b) => +(a >= b),
    "=": (a, b) => +(a === b), "==": (a, b) => +(a === b), "!=": (a, b) => +(a !== b), "<>": (a, b) => +(a !== b),
  });
  const add = (): Sum => chain(multiply, { "+": (a, b) => a + b, "-": (a, b) => a - b });
  const multiply = (): Sum => chain(sign, { "*": (a, b) => a * b, "/": (a, b) => a / b, "%": (a, b) => a % b });
  const sign = (): Sum => {
    if (take("-")) { const a = sign(); return (get) => -a(get); }
    return take("+") ? sign() : power();
  };
  const power = (): Sum => {
    const a = value();
    if (!take("^")) return a;
    const b = sign();
    return (get) => a(get) ** b(get);
  };
  const value = (): Sum => {
    let out = single();
    // 5% is a share, unless something to divide by follows.
    while (parts[at] === "%" && !/^[\w(.]/.test(parts[at + 1] ?? "")) { at++; const a = out; out = (get) => a(get) / 100; }
    return out;
  };
  const single = (): Sum => {
    const part = parts[at++] ?? "";
    if (part === "(") { const inside = compare(); need(")"); return inside; }
    if (/^[\d.]*\d/.test(part)) { const n = Number(part); return () => n; }
    if (!/^[a-z_]/.test(part)) throw 0;
    if (take("(")) {
      const work = Object.hasOwn(functions, part) ? functions[part] : undefined, given = [compare()];
      while (take(",", ";")) given.push(compare());
      need(")");
      if (!work) throw 0;
      return (get) => work(...given.map((g) => g(get)));
    }
    uses.add(part);
    return (get) => get(part);
  };
  try {
    const out = compare();
    return at === parts.length ? out : undefined;
  } catch { return undefined; }
}

/** A number as people type one: 32,768 or 1.5 or 1,5 or $20. NaN if it isn't one. */
export function number(text: string): number {
  let s = text.trim().replace(/^[$€£¥₹]\s*|\s*[%$€£¥₹]$/g, "").replace(/[\s_’']/g, "");
  if (/^[+-]?\d{1,3}(,\d{3})+(\.\d+)?$/.test(s)) s = s.replace(/,/g, "");
  else if (/^[+-]?\d{1,3}(\.\d{3})+,\d+$/.test(s)) s = s.replace(/\./g, "").replace(",", ".");
  else s = s.replace(/^([+-]?\d*),(\d+)$/, "$1.$2");
  return /^[+-]?(\d+\.?\d*|\.\d+)(e[+-]?\d+)?$/i.test(s) ? Number(s) : NaN;
}

/** A result as it is shown, with its unit. */
export function shown(n: number, unit: string): string {
  if (!Number.isFinite(n)) return "—";
  const money = /^([$€£¥₹])\s*(.*)$/.exec(unit), size = Math.abs(n);
  const how: Intl.NumberFormatOptions = money ? { minimumFractionDigits: 2, maximumFractionDigits: 2 } :
    size >= 1e15 ? { notation: "scientific", maximumFractionDigits: 3 } : size >= 1 || !size ? { maximumFractionDigits: 2 } : { maximumSignificantDigits: 3 };
  const text = size.toLocaleString("en-US", how), minus = n < 0 && /[1-9]/.test(text) ? "−" : "";
  if (money) return minus + money[1] + text + (money[2] && " " + money[2]);
  return minus + text + (unit === "%" ? "%" : unit && " " + unit);
}

interface Choice { label: string; value: number }
interface Range { min: number; max: number; step: number }
interface Field { name: string; label: string; unit: string; start: string; value: number; scale: number; choices: Choice[]; range?: Range }
interface Result { name: string; label: string; unit: string; formula: string }

function choicesOf(text: string): Choice[] {
  const split = (by: RegExp) => text.split(by).map((s) => s.trim()).filter(Boolean);
  let parts = split(/,\s+|,(?!\d{3}(?!\d))/); // the comma in 32,768 doesn't part two choices
  if (parts.length === 1) parts = split(/,/);
  return parts.map((part) => {
    const named = /^(.*?)\s*[=:]\s*([^=:]+)$/.exec(part), value = number(named ? named[2] : part);
    return { label: named ? named[1] : Number.isNaN(value) || /%/.test(part) ? part : value.toLocaleString("en-US", { maximumFractionDigits: 10 }), value };
  });
}

const tidy = (n: number) => Number(n.toPrecision(12)); // 6 and not 6.000000000000001

/** The slider for "1 to 40", "0-15" or "0 to 15 step 0.5". */
function rangeOf(text: string, start: number, share: boolean): Range | undefined {
  const m = /^(\S+?)\s*(?:to|\.{2,3}|–|-)\s*([^\s-]+)(?:\s*[,;(]?\s*(?:step|by|in steps of)\s*([\d.,]+)\)?)?$/i.exec(text.trim());
  if (!m) return undefined;
  const min = number(m[1]), max = number(m[2]);
  if (!(max > min)) return undefined;
  // About a hundred stops, on round numbers.
  const rough = (max - min) / 100, ten = 10 ** Math.floor(Math.log10(rough));
  let step = m[3] ? number(m[3]) : tidy(ten * (rough / ten < 1.6 ? 1 : rough / ten < 3.5 ? 2 : rough / ten < 7.5 ? 5 : 10));
  if (!m[3] && !share && [min, max, start].every(Number.isInteger)) step = Math.max(1, step);
  if (!(step > 0)) return undefined;
  return Number.isNaN(start) ? { min, max, step } : { min: Math.min(min, start), max: Math.max(max, start), step };
}

/** A name as formulas use it. */
const slug = (s: string) => s.toLowerCase().replace(/[^a-z0-9_]+/g, "_").replace(/^_+|_+$/g, "").replace(/^(?=\d)/, "_");

function read(text: string): { title: string; note: string; fields: Field[]; results: Result[] } | undefined {
  const fields: Field[] = [], results: Result[] = [], notes: string[] = [], signed = new Set<string>();
  // Small models mix up the name and the label, so formulas may use both.
  const called = new Map<string, string>(), also = new Map<string, string>();
  let title = "";
  for (const raw of text.split("\n")) {
    const line = raw.trim().replace(/^\||\|$/g, "").trim();
    if (!line || /^[\s|:-]+$/.test(line)) continue;
    const cells = line.split("|").map((c) => c.trim());
    const word = /^(title|note)\s*[:|]\s*(.+)$/i.exec(line);
    if (word) { if (word[1].toLowerCase() === "title") title = word[2]; else notes.push(word[2]); continue; }
    if (cells.length === 1) {
      if (!title && !fields.length) title = line.replace(/^#+\s*/, ""); else notes.push(line);
      continue;
    }
    if (cells.length < 3) return undefined;
    // A range where the value goes starts in the middle.
    const only = rangeOf(cells[2], NaN, false);
    if (only) cells.splice(2, 1, String(tidy(Math.round((only.min + only.max) / 2 / only.step) * only.step)), cells[2]);
    const name = slug(cells[0]), [, second, start, extra = "", last = ""] = cells, plain = number(start);
    if (name === "name" && second.toLowerCase() === "label") continue; // the headings of a table
    if (!name || called.has(cells[0].toLowerCase()) || [...fields, ...results].some((f) => f.name === name)) return undefined;
    const label = /\s/.test(cells[0]) && !/\s/.test(second) || !second ? cells[0] : second;
    called.set(cells[0].toLowerCase(), name);
    if (second && !also.has(second.toLowerCase())) also.set(second.toLowerCase(), name);
    const percent = [extra, last].some((s) => /%/.test(s)) || /%$/.test(start), range = rangeOf(extra, plain, percent);
    const choices = !range && /[,=]/.test(extra) ? choicesOf(extra) : [], unit = range || choices.length ? last : extra;
    if (choices.some((c) => Number.isNaN(c.value))) return undefined;
    let picked = choices.find((c) => c.label.toLowerCase() === start.toLowerCase()) ?? choices.find((c) => c.value === plain);
    if (choices.length && !picked && !Number.isNaN(plain)) choices.unshift(picked = { label: start, value: plain });
    if (picked || !Number.isNaN(plain)) {
      fields.push({ name, label, unit: unit || (percent && !choices.length ? "%" : ""), start: picked ? "" : start.replace(/^[$€£¥₹]\s*|\s*[%$€£¥₹]$/g, ""), value: picked?.value ?? plain, scale: percent ? 0.01 : 1, choices, range });
      if (/%/.test(start)) signed.add(name);
    } else if (choices.length) return undefined;
    else results.push({ name, label, unit, formula: start });
  }
  const words = new Map([...also, ...called]), plainNames = new Set([...fields, ...results].map((f) => f.name));
  const long = [...words.keys()].filter((w) => w !== words.get(w) && !plainNames.has(w)).sort((a, b) => b.length - a.length);
  const any = long.length ? new RegExp(`(?<![\\w.])(?:${long.map((w) => w.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")).join("|")})(?!\\w)`, "gi") : undefined;
  let good = results.map((r) => {
    const uses = new Set<string>(), text = any ? r.formula.replace(any, (w) => words.get(w.toLowerCase())!) : r.formula;
    return { ...r, formula: text, uses, works: !!formula(text, uses) };
  }).filter((r) => r.works);
  // A result that can't be worked out is left out, with those that need it.
  for (let before = -1; before !== good.length;) {
    before = good.length;
    const names = new Set([...fields, ...good].map((f) => f.name));
    good = good.filter((r) => [...r.uses].every((u) => names.has(u) || Object.hasOwn(constants, u)));
  }
  if (!fields.length || !good.length) return undefined;
  // Some models divide a rate by 100 in the formula and some leave that out.
  // It must happen once. And some write 6% as 0.06, with % for its unit.
  for (const f of fields) if (f.scale !== 1) {
    if (good.some((r) => r.uses.has(f.name) && /\/\s*\(?\s*(100|1200)\b|(?<![\d.])0?\.01\b/.test(r.formula))) f.scale = 1;
    else if (!f.choices.length && !signed.has(f.name) && f.value > 0 && f.value < 1 && (!f.range || f.range.max <= 1)) {
      f.value = tidy(f.value * 100);
      f.start = String(f.value);
      if (f.range) f.range = { min: tidy(f.range.min * 100), max: tidy(f.range.max * 100), step: tidy(f.range.step * 100) };
    }
  }
  return { title, note: notes.join(" "), fields, results: good };
}

/** Works out every result. `values` holds what is in the boxes. */
function work(results: { name: string; formula: string }[], values: Map<string, number>): number[] {
  const sums = new Map(results.map((r) => [r.name, formula(r.formula)])), known = new Map(values);
  const get: Get = (name) => {
    if (!known.has(name)) {
      known.set(name, NaN); // a formula that leads back to itself has no result
      known.set(name, sums.get(name)?.(get) ?? constants[name] ?? NaN);
    }
    return known.get(name)!;
  };
  return results.map((r) => get(r.name));
}

/** The calculator as HTML, or "" for a block that can't be read, which is then
 *  shown as text. */
export function calculator(text: string, unfinished = false): string {
  if (unfinished) return '<div class="calc"><p>Making a calculator…</p></div>';
  const c = read(text);
  if (!c) return "";
  const first = work(c.results, new Map(c.fields.map((f) => [f.name, f.value * f.scale])));
  const fields = c.fields.map((f) => {
    const name = `<span>${esc(f.label)}${f.unit ? ` (${esc(f.unit)})` : ""}</span>`, about = `data-calc="${f.name}" data-scale="${f.scale}"`;
    if (!f.choices.length) {
      const box = `<label>${name}<input ${about} type="text" inputmode="decimal" autocomplete="off" value="${esc(f.start)}"></label>`;
      return f.range ? `<div class="calc-slide">${box}<input type="range" min="${f.range.min}" max="${f.range.max}" step="any" value="${f.value}" data-step="${f.range.step}" aria-label="${esc(f.label)}"></div>` : box;
    }
    const on = f.choices.findIndex((o) => o.value === f.value);
    // A few short names are quicker to tap than to look for in a menu.
    if (f.choices.length < 5 && f.choices.some((o) => Number.isNaN(number(o.label))) && f.choices.map((o) => o.label).join("").length < 32) {
      return `<div class="calc-pick" role="radiogroup" aria-label="${esc(f.label)}" ${about}>${name}<div>${f.choices.map((o, i) =>
        `<button type="button" role="radio" aria-checked="${i === on}" data-value="${o.value}"><i></i>${esc(o.label)}</button>`).join("")}</div></div>`;
    }
    return `<label>${name}<select ${about}>${f.choices.map((o, i) => `<option value="${o.value}"${i === on ? " selected" : ""}>${esc(o.label)}</option>`).join("")}</select></label>`;
  });
  return `<div class="calc" data-block="${esc(text)}">${c.title ? `<b class="calc-title">${esc(c.title)}</b>` : ""}<div class="calc-fields">${fields.join("")}</div>` +
    `<div class="calc-results" aria-live="polite">${c.results.map((r, i) => `<div><span>${esc(r.label)}</span><output data-name="${r.name}" data-formula="${esc(r.formula)}" data-unit="${esc(r.unit)}">${esc(shown(first[i], r.unit))}</output></div>`).join("")}</div>` +
    `${c.note ? `<p>${esc(c.note)}</p>` : ""}</div>`;
}

function refresh(box: Element) {
  const values = new Map<string, number>();
  for (const f of box.querySelectorAll<HTMLElement>("[data-calc]")) {
    const text = f instanceof HTMLInputElement || f instanceof HTMLSelectElement ? f.value : f.querySelector<HTMLElement>('[aria-checked="true"]')?.dataset.value ?? "";
    const n = number(text);
    values.set(f.dataset.calc!, n * Number(f.dataset.scale));
    if (f instanceof HTMLInputElement) f.setAttribute("aria-invalid", String(Number.isNaN(n)));
  }
  const out = [...box.querySelectorAll<HTMLElement>("output[data-formula]")];
  const n = work(out.map((o) => ({ name: o.dataset.name!, formula: o.dataset.formula! })), values);
  out.forEach((o, i) => { o.textContent = shown(n[i], o.dataset.unit ?? ""); });
}

/** Makes every calculator on the page work, also ones that come later. */
export function runCalculators() {
  const changed = (e: Event) => {
    // A slider and the box above it follow each other.
    const from = e.target, both = from instanceof HTMLInputElement && from.closest(".calc-slide");
    if (both) {
      const slider = both.querySelector<HTMLInputElement>('[type="range"]')!, typed = both.querySelector<HTMLInputElement>("[data-calc]")!;
      if (from === slider) {
        const step = Number(slider.dataset.step), n = tidy(Math.round(Number(slider.value) / step) * step);
        typed.value = Math.min(Number(slider.max), Math.max(Number(slider.min), n)).toLocaleString("en-US", { maximumFractionDigits: 10 });
        refresh(slider.closest(".calc")!);
        return;
      }
      if (!Number.isNaN(number(typed.value))) slider.value = String(number(typed.value));
    }
    const box = (e.target as Element).closest?.("[data-calc]") && (e.target as Element).closest(".calc");
    if (box) refresh(box);
  };
  document.addEventListener("input", changed);
  document.addEventListener("click", (e) => {
    const button = (e.target as Element).closest?.(".calc-pick button");
    if (!button) return;
    for (const b of button.parentElement!.children) b.setAttribute("aria-checked", String(b === button));
    refresh(button.closest(".calc")!);
  });
}
