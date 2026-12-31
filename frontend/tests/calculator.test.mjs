import { test, before, after } from "node:test";
import assert from "node:assert/strict";
import { createServer } from "vite";

let server, c;
before(async () => {
  server = await createServer({ configFile: false, server: { middlewareMode: true, hmr: false }, optimizeDeps: { noDiscovery: true } });
  c = await server.ssrLoadModule("/src/lib/calculator.ts");
});
after(() => server.close());

const sum = (text, values = {}) => c.formula(text)?.((n) => values[n] ?? NaN);
const results = (html) => [...html.matchAll(/<output[^>]*>([^<]*)<\/output>/g)].map((m) => m[1]);

test("formulas", () => {
  for (const [text, want] of [["2 + 3 * 4", 14], ["(2 + 3) * 4", 20], ["-2^2", -4], ["2^3^2", 512], ["2 ** -1", 0.5], ["10 / 4", 2.5], ["7 % 4", 3], ["200 * 5%", 10], ["5% * 200", 10],
    ["= Math.max(1, 3) + min(4; 2)", 5], ["FV = 2 * [3 + 1]", 8], ["round(2.345, 2)", 2.35], ["log(1000) + log(8, 2) + ln(1)", 6], ["if(3 >= 2, 10, 20)", 10], ["1.5e3 × 2 ÷ 3", 1000], [".5 - 1", -0.5], ["2 − 5", -3]])
    assert.ok(Math.abs(sum(text) - want) < 1e-9, `${text} gave ${sum(text)}`);
  assert.equal(sum("Price * qty", { price: 3, qty: 4 }), 12);
});

test("nothing but arithmetic is understood", () => {
  for (const text of ["", "alert(1)", "constructor(1)", "a.b", "'x'", "1 +", "(1", "1)", "2 3", "x => x", "a = b = ", "toString()", "1;2", "(".repeat(500)])
    assert.equal(c.formula(text), undefined, text);
});

test("numbers as people type them", () => {
  for (const [text, want] of [["32,768", 32768], ["1,234,567.5", 1234567.5], ["1,5", 1.5], ["1.234,5", 1234.5], ["$20", 20], ["7%", 7], ["1 000", 1000], [".5", 0.5], ["-3", -3], ["5.", 5]]) assert.equal(c.number(text), want, text);
  for (const text of ["", "abc", "1,2,3", "1.2.3", "--1"]) assert.ok(Number.isNaN(c.number(text)), text);
  for (const [n, unit, want] of [[8, "GiB", "8 GiB"], [1234.5, "$", "$1,234.50"], [-3, "€ per month", "−€3.00 per month"], [0.012345, "", "0.0123"], [12.5, "%", "12.5%"], [0.1 + 0.2, "", "0.3"], [1 / 0, "$", "—"], [0, "", "0"], [-0.001, "$", "$0.00"]])
    assert.equal(c.shown(n, unit), want);
});

test("the KV cache calculator", () => {
  const html = c.calculator(`KV cache memory
tokens | Context tokens | 32,768 | 4,096, 8,192, 32,768, 131,072
layers | Transformer layers | 64
heads | KV heads | 8
dim | Head dimension | 128
bytes | Cache precision | F16 | F32=4, F16=2, Q8=1, Q4=0.5
size | Estimated KV cache memory | 2 * tokens * layers * heads * dim * bytes / 1024^3 | GiB
note | Excludes model weights.`);
  assert.deepEqual(results(html), ["8 GiB"]);
  assert.equal(html.match(/<option/g).length, 4);
  assert.match(html, /<option value="32768" selected>32,768</);
  assert.equal(html.match(/role="radio"/g).length, 4);
  assert.match(html, /aria-checked="true" data-value="2"><i><\/i>F16/);
});

test("a rate counts as a share once", () => {
  const loan = (rate, f) => results(c.calculator(`sum | Loan | 1200 | $\nrate | Rate | ${rate}\npay | Interest | ${f} | $`))[0];
  for (const [rate, f] of [["5 | %", "sum * rate / 100"], ["5 | %", "sum * rate"], ["5%", "sum * rate"], ["5%", "sum * rate/100"], ["5%", "sum * rate * 0.01"], ["5%", "sum * rate/12/100*12"], ["5", "sum * rate / 100"], ["5% | 5%, 7%", "sum * rate"], ["5 | %", "(sum * rate) / 100"], ["5 | %", "(sum / 100) * rate"], ["5 | %", "sum * (rate * 12 / 1200)"]])
    assert.equal(loan(rate, f), "$60.00", rate + " · " + f);
});

test("results build on each other, and a table works too", () => {
  assert.deepEqual(results(c.calculator("| name | label | value | unit |\n|---|---|---|---|\n| a | A | 2 | |\n| b | Twice | a * 2 | |\n| c | Four times | b * 2 | m |")), ["4", "8 m"]);
  // One that can't be worked out goes, with what needs it.
  assert.deepEqual(results(c.calculator("w | Weight | 70 | kg\nh | Height | 1.75 | m\nbmi | BMI | w / (h * h) |\ncategory | Category | Formula |\nb | B | category + 1")), ["22.86"]);
  assert.deepEqual(results(c.calculator("a | A | 2\nb | B | c + a\nc | C | b + a")), ["—", "—"]);
});

test("a block that can't be read stays text, and what is in it stays text", () => {
  for (const text of ["", "hello", "a | A | 2", "a | A | 2\nb | B | a * missing", "a | A | 2\nb | B | fetch(a)", "a | A | 2\na | B | a * 2", "| A | 2\nc | C | 1+1"]) assert.equal(c.calculator(text), "", text);
  const html = c.calculator('<img src=x onerror=1>\na | "><script>1</script> | 2 | <b>\nb | B | a * 2 | "><i>');
  assert.doesNotMatch(html, /<script|<img|<b>/);
  assert.match(c.calculator("a | A", true), /Making a calculator/);
});

test("sliders", () => {
  const slider = (line) => /<input type="range" min="([^"]*)" max="([^"]*)" step="any" value="([^"]*)" data-step="([^"]*)"/.exec(c.calculator(line + "\nz | Z | a * 1"))?.slice(1).map(Number);
  for (const [line, want] of [["a | A | 30 | 1 to 40 | years", [1, 40, 30, 1]], ["a | A | 6 | 0-15 | %", [0, 15, 6, 0.1]], ["a | A | 20,000 | $1,000 to $50,000 | $", [1000, 50000, 20000, 500]],
    ["a | A | 7.5 | 2 to 20", [2, 20, 7.5, 0.2]], ["a | A | 5 | 0 to 10 step 0.5", [0, 10, 5, 0.5]], ["a | A | 90 | 1 to 40", [1, 90, 90, 1]], ["a | A | 1.00 to 5000.00 | $", [1, 5000, 2500, 50]], ["a | A | 0.06 | 0 to 0.15 | %", [0, 15, 6, 0.1]]])
    assert.deepEqual(slider(line), want, line);
  for (const line of ["a | A | 5 | km", "a | A | 5 | 1, 5, 9", "a | A | 5 | One=5, Two=9", "a | A | 5 | 9 to 1", "a | A | 5 | kg-m"]) assert.equal(slider(line), undefined, line);
});

test("a small model's mix of names and labels", () => {
  const html = c.calculator(`Loan Amount | Principal | 20000 | $
Annual Interest Rate | Rate | 0.06 | %
Loan Term | Term | 60 | months
Monthly Payment | Payment | (Principal * Rate / 12) / (1 - (1 + Rate / 12)**(-Term)) | $
Total | Total | Monthly Payment * Loan Term | $`);
  assert.deepEqual(results(html), ["$386.66", "$23,199.36"]);
  assert.match(html, /<span>Annual Interest Rate \(%\)<\/span><input[^>]*value="6"/);
});
